package monitor

import (
	"context"
	"fmt"
	"os"
	"sort"
	"time"

	"xkeen-panel/internal/models"
	"xkeen-panel/internal/xkeen"
)

const fastRecoveryThresholdMs = 400

func (w *Watchdog) configureVerified() {
	if w.verifiedProbe != nil {
		return
	}
	rt := w.detector.Runtime()
	p := &xkeen.VPNProber{Binary: rt.CoreBin, Mark: w.config.VerifiedFailover.BypassMark,
		URLs: w.config.HealthCheckURLs, Timeout: time.Duration(w.config.VerifiedFailover.ProbeTimeoutSec) * time.Second}
	w.verifiedProbe = p.Probe
	w.verifiedApplier = &xkeen.VerifiedApplier{Path: w.config.OutboundsFile, DataDir: w.config.DataDir,
		Validate: func() error {
			output, err := xkeen.ValidateXray(rt)
			if err != nil {
				return fmt.Errorf("%s", xkeen.TailLines(output, 4))
			}
			return nil
		},
		Restart: func() error {
			_, err := xkeen.RestartAndWait(rt.Dispatcher)
			return err
		},
		Running: func() bool { return xkeen.IsRunning(xkeen.CoreXray) }, Probe: w.verifiedProbe,
	}
}

// PrepareVerified verifies the supported layout and recovers an interrupted
// transaction before timers and the web API can change anything.
func (w *Watchdog) PrepareVerified() error {
	w.operationMu.Lock()
	defer w.operationMu.Unlock()
	rt := w.detector.Runtime()
	if rt.Core != xkeen.CoreXray || !rt.Installed {
		return fmt.Errorf("для проверяемого переключения нужен установленный XKeen с Xray")
	}
	if _, err := os.Stat(rt.CoreBin); err != nil {
		return fmt.Errorf("ядро Xray не найдено: %w", err)
	}
	w.configureVerified()
	if err := w.verifiedApplier.Recover(); err != nil {
		return fmt.Errorf("восстановление прерванного переключения: %w", err)
	}
	ready, changed, routeErr := xkeen.EnsureProbeRoute(rt, w.config.VerifiedFailover.ProbeAddr, w.detector.Topology())
	if routeErr == nil && ready && changed {
		_, routeErr = xkeen.RestartAndWait(rt.Dispatcher)
	}
	if routeErr == nil && ready {
		w.liveProbe = func(ctx context.Context, _ map[string]interface{}) (xkeen.ProbeResult, error) {
			return xkeen.ProbeRunningXray(ctx, w.config.VerifiedFailover.ProbeAddr, w.config.HealthCheckURLs,
				time.Duration(w.config.VerifiedFailover.ProbeTimeoutSec)*time.Second)
		}
		w.liveSpeedProbe = func(ctx context.Context) (float64, error) {
			return xkeen.MeasureRunningSpeed(ctx, w.config.VerifiedFailover.ProbeAddr, 20*time.Second)
		}
		if len(w.config.HealthCheckURLs) > 0 {
			w.fastProbe = func(ctx context.Context) error {
				return xkeen.ProbeRunningTCP(ctx, w.config.VerifiedFailover.ProbeAddr,
					w.config.HealthCheckURLs[0], 900*time.Millisecond)
			}
		}
	} else {
		w.writeLog("[VERIFY] Локальный маршрут Xray недоступен, проверка доступности использует тестовое ядро: %v", routeErr)
	}
	ob, err := xkeen.SingleProxy(w.config.OutboundsFile)
	if err != nil {
		return err
	}
	w.rememberVerifiedCurrent(ob)
	return nil
}

// runFastVerifiedChecks uses a single short TCP connection per second while
// idle. Two failures trigger the normal HTTPS confirmation and recovery path.
func (w *Watchdog) runFastVerifiedChecks(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	failures := 0
	var nextConfirmation time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if !w.IsActive() || xkeen.IsRestarting() || time.Now().Before(nextConfirmation) {
			failures = 0
			continue
		}
		if !w.operationMu.TryLock() {
			failures = 0
			continue
		}
		w.operationMu.Unlock()
		pulseCtx, cancel := context.WithTimeout(ctx, 900*time.Millisecond)
		err := w.fastProbe(pulseCtx)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			failures = 0
			continue
		}
		failures++
		if failures < 2 {
			continue
		}
		failures = 0
		w.writeLog("[FAST] Две короткие проверки не прошли; подтверждаю сбой через HTTPS")
		w.checkVerified(ctx)
		// Avoid repeated full TLS checks when the short target alone is blocked.
		nextConfirmation = time.Now().Add(15 * time.Second)
	}
}

// Keep the last matched logical name while a subscription rotates its IP.
// Never guess a country/name for a configuration that was not matched before.
// All access is serialized by operationMu.
func (w *Watchdog) rememberVerifiedCurrent(ob map[string]interface{}) {
	var saved verifiedIdentity
	var haveSaved bool
	if w.verifiedCurrentOB == nil || !xkeen.SameOutbound(ob, w.verifiedCurrentOB) {
		w.manualSlowChoice = false
		saved, haveSaved = w.loadVerifiedIdentity(ob)
		if haveSaved {
			w.manualSlowChoice = saved.ManualSlowChoice
		}
	}
	w.subscription.ReconcileActive(ob)
	if server := w.subscription.GetActiveServer(); server != nil {
		w.verifiedCurrent = server
		w.verifiedCurrentOB = ob
	} else if w.verifiedCurrentOB == nil || !xkeen.SameOutbound(ob, w.verifiedCurrentOB) {
		w.verifiedCurrent = nil
		w.verifiedCurrentOB = nil
		if haveSaved {
			w.verifiedCurrent = &models.Server{Name: saved.Name, Protocol: saved.Protocol,
				Country: saved.Country, CountryOverride: saved.CountryOverride, SourceID: saved.SourceID}
			w.verifiedCurrentOB = ob
		}
	}
	w.updateVerifiedIdentity(ob)
}

func (w *Watchdog) acceptableQuality(result xkeen.ProbeResult) bool {
	p := w.config.VerifiedFailover
	return result.OK && (!p.QualityEnabled || (result.Latency >= 0 && result.Latency <= p.QualityThresholdMs))
}

// Allow Xray to open its listener and the process cache to expire after start.
// Queue a read-only check so startup alone cannot trigger a server change.
func (w *Watchdog) RequestCoreStatus() {
	if !w.config.VerifiedFailover.Enabled {
		return
	}
	time.AfterFunc(2500*time.Millisecond, func() {
		select {
		case w.statusRequested <- struct{}{}:
		default:
		}
	})
}

func (w *Watchdog) checkVerified(ctx context.Context) {
	w.checkVerifiedMode(ctx, false)
}

func (w *Watchdog) checkVerifiedMode(ctx context.Context, statusOnly bool) {
	ctx, finish, err := w.lockVerifiedOperation(ctx, false)
	if err != nil {
		return
	}
	defer finish()
	if xkeen.IsRestarting() || ctx.Err() != nil {
		return
	}
	w.configureVerified()
	statusOnly = statusOnly || !w.IsActive()
	if statusOnly && !w.verifiedApplier.Running() {
		w.MarkCoreStopped()
		return
	}
	if statusOnly && w.liveProbe == nil {
		w.writeLog("[STATUS] Проверка недоступна: нет локального маршрута Xray")
		return
	}
	ob, err := xkeen.SingleProxy(w.config.OutboundsFile)
	if err != nil {
		w.writeLog("[VERIFY] %v", err)
		return
	}
	w.rememberVerifiedCurrent(ob)
	probe := w.verifiedProbe
	if w.liveProbe != nil {
		probe = w.liveProbe
	}
	result, probeErr := probe(ctx, ob)
	if ctx.Err() != nil {
		return
	}
	running := w.verifiedApplier.Running()
	ok := probeErr == nil && result.OK && running
	poor := ok && !w.acceptableQuality(result)
	w.mu.Lock()
	w.lastCheck = time.Now()
	w.connected = ok
	w.lastLatency = result.Latency
	if ok && !statusOnly {
		w.failCount = 0
		if poor {
			if w.manualSlowChoice {
				w.qualityFailCount = 0
			} else {
				w.qualityFailCount++
			}
		} else {
			w.qualityFailCount = 0
		}
	} else if !ok {
		if !statusOnly {
			w.failCount++
		}
		w.qualityFailCount = 0
		w.speedFailCount = 0
		w.lastSpeedMbps = 0
		w.lastSpeedCheck = time.Time{}
		w.lastLatency = -1
	}
	fails := w.failCount
	qualityFails := w.qualityFailCount
	w.mu.Unlock()
	if ok {
		w.confirmConnection(ob, time.Now(), false)
	} else {
		w.endConnection()
	}
	w.publishStatus()
	if !ok && result.Diagnostics != "" {
		w.writeLog("[VERIFY] Проверка HTTPS: %s", result.Diagnostics)
	}
	if statusOnly {
		w.writeLog("[STATUS] VPN=%v, HTTPS %d/%d, ядро=%v", ok, result.Successes, result.Total, running)
		return
	}
	if ok && w.config.VerifiedFailover.SpeedEnabled && w.liveSpeedProbe != nil &&
		time.Since(w.lastSpeedCheck) >= time.Duration(w.config.VerifiedFailover.SpeedCheckIntervalSec)*time.Second {
		w.mu.Lock()
		w.lastSpeedCheck = time.Now()
		w.mu.Unlock()
		mbps, speedErr := w.liveSpeedProbe(ctx)
		if ctx.Err() != nil {
			return
		}
		if speedErr != nil {
			w.writeLog("[SPEED] Проверка скорости недоступна: %v", speedErr)
		} else {
			w.mu.Lock()
			w.lastSpeedMbps = mbps
			if mbps < float64(w.config.VerifiedFailover.SpeedThresholdMbps) {
				w.speedFailCount++
			} else {
				w.speedFailCount = 0
			}
			slowCount := w.speedFailCount
			w.mu.Unlock()
			w.writeLog("[SPEED] %.1f Мбит/с, порог %d Мбит/с, медленных проверок %d/2", mbps, w.config.VerifiedFailover.SpeedThresholdMbps, slowCount)
			w.publishStatus()
			if slowCount >= 2 {
				if err := w.refreshSubscriptionAutomatically(ctx); err != nil {
					w.writeLog("[SPEED] Обновление подписки недоступно, использую сохранённые серверы: %v", err)
				}
				if err := w.tryVerifiedCandidatesMode(ctx, ob, nil, false, true); err != nil && ctx.Err() == nil {
					w.writeLog("[SPEED] Замена не найдена: %v", err)
				}
				return
			}
		}
	}
	if ok && !poor {
		w.writeLog("[VERIFY] VPN работает: HTTPS %d/%d, %d мс", result.Successes, result.Total, result.Latency)
		w.returnVerifiedPriority(ctx, ob)
		return
	}
	if poor {
		if w.manualSlowChoice {
			// The owner deliberately accepted this latency. Do not undo that
			// choice because of quality alone; keep testing for a healthy priority.
			w.writeLog("[QUALITY] Задержка %d мс, ручной выбор сохранён", result.Latency)
			w.returnVerifiedPriority(ctx, ob)
			return
		}
		w.writeLog("[QUALITY] Задержка %d мс выше %d мс, проверка %d/%d", result.Latency, w.config.VerifiedFailover.QualityThresholdMs, qualityFails, w.config.VerifiedFailover.QualityFailCount)
		if qualityFails < w.config.VerifiedFailover.QualityFailCount {
			return
		}
	} else {
		w.writeLog("[VERIFY] VPN не подтвердился: HTTPS %d/%d, ядро=%v, попытка %d/%d", result.Successes, result.Total, running, fails, w.config.VerifiedFailover.OfflineFailCount)
		if probeErr != nil {
			w.writeLog("[VERIFY] Ошибка проверки: %v", probeErr)
		}
		if fails < w.config.VerifiedFailover.OfflineFailCount {
			if fails == 1 {
				// The status is already offline. Try a fast preferred replacement
				// now; keep the configured failure count for slower fallbacks.
				if err := w.refreshSubscriptionAutomatically(ctx); err != nil {
					w.writeLog("[VERIFY] Обновление недоступно, использую сохранённые серверы: %v", err)
				}
				w.rememberVerifiedCurrent(ob)
				if err := w.tryVerifiedCandidatesMode(ctx, ob, nil, true); err != nil && ctx.Err() == nil {
					w.writeLog("[VERIFY] Быстрый поиск: %v", err)
				}
			}
			return
		}
	}
	if time.Since(w.lastVerifiedAttempt) < time.Duration(w.config.VerifiedFailover.RetryIntervalSec)*time.Second {
		return
	}
	w.lastVerifiedAttempt = time.Now()
	// A fresh subscription is helpful, but recovery still works from the cached
	// list if the provider is unreachable. Never apply its first entry blindly.
	if err := w.refreshSubscriptionAutomatically(ctx); err != nil {
		w.writeLog("[VERIFY] Обновление недоступно, использую сохранённые серверы: %v", err)
	}
	w.rememberVerifiedCurrent(ob)
	if err := w.failoverVerified(ctx, ob); err != nil {
		w.writeLog("[VERIFY] %v", err)
	}
}

func (w *Watchdog) returnVerifiedPriority(ctx context.Context, current map[string]interface{}) {
	p := w.config.VerifiedFailover
	// A preferred source that has not been configured cannot supply a better
	// candidate. Keep checking country/name preferences within the active one.
	sources := w.subscription.GetData()
	if (p.SourcePriority == "second" && sources.SecondaryURL == "") || (p.SourcePriority == "first" && sources.URL == "") {
		p.SourcePriority = "all"
	}
	if !p.ReturnToPriority || w.verifiedCurrent == nil || !xkeen.PolicyHasHigherPriority(*w.verifiedCurrent, p) {
		return
	}
	interval := time.Duration(p.PriorityCheckSec) * time.Second
	if time.Since(w.lastPriorityAttempt) < interval || time.Since(w.lastVerifiedSwitch) < interval {
		return
	}
	w.lastPriorityAttempt = time.Now()
	logicalCurrent := *w.verifiedCurrent
	w.writeLog("[PRIORITY] Обновляю подписку и проверяю более приоритетные серверы")
	if err := w.refreshSubscriptionAutomatically(ctx); err != nil {
		w.writeLog("[PRIORITY] Обновление недоступно, использую сохранённый список: %v", err)
	}
	w.rememberVerifiedCurrent(current)
	if w.verifiedCurrent != nil {
		logicalCurrent = *w.verifiedCurrent
	}
	if err := w.tryVerifiedCandidates(ctx, current, &logicalCurrent); err != nil {
		w.writeLog("[PRIORITY] %v", err)
	}
}

func (w *Watchdog) failoverVerified(ctx context.Context, current map[string]interface{}) error {
	return w.tryVerifiedCandidates(ctx, current, nil)
}

func (w *Watchdog) tryVerifiedCandidates(ctx context.Context, current map[string]interface{}, higherThan *models.Server) error {
	return w.tryVerifiedCandidatesMode(ctx, current, higherThan, false)
}

func (w *Watchdog) tryVerifiedCandidatesMode(ctx context.Context, current map[string]interface{}, higherThan *models.Server, fastOnly bool, speedOnly ...bool) error {
	checkSpeed := len(speedOnly) > 0 && speedOnly[0]
	if err := ctx.Err(); err != nil {
		return err
	}
	// If rollback previously failed, restore it before attempting another write;
	// otherwise the new transaction could overwrite the only recovery copy.
	if err := w.verifiedApplier.Recover(); err != nil {
		return err
	}
	if ob, err := xkeen.SingleProxy(w.config.OutboundsFile); err == nil {
		current = ob
	} else {
		return err
	}
	candidates := w.verifiedCandidates(current, higherThan, true)
	if fastOnly {
		preferred := make([]verifiedCandidate, 0, len(candidates))
		for _, candidate := range candidates {
			if fastRecoveryPriority(candidate.server, w.config.VerifiedFailover) {
				preferred = append(preferred, candidate)
			}
		}
		candidates = preferred
	}
	w.mu.RLock()
	urgent := higherThan == nil && !w.connected
	w.mu.RUnlock()
	allowSlowFallback := urgent && !fastOnly
	type slowCandidate struct {
		candidate verifiedCandidate
		latency   int
		order     int
	}
	var slow []slowCandidate
	rememberSlow := func(candidate verifiedCandidate, latency, order int) {
		if !allowSlowFallback || latency < 0 || latency > 7999 {
			return
		}
		for _, item := range slow {
			if item.candidate.server.RawURI == candidate.server.RawURI {
				return
			}
		}
		slow = append(slow, slowCandidate{candidate: candidate, latency: latency, order: order})
	}
	for len(candidates) > 0 {
		if ctx.Err() != nil || !w.IsActive() {
			return fmt.Errorf("автопереключение отменено")
		}
		picked := -1
		var result xkeen.ProbeResult
		seen := make([]bool, len(candidates))
		good := make([]bool, len(candidates))
		results := make([]xkeen.ProbeResult, len(candidates))
		pickFast := func() bool {
			for j := range candidates {
				if !good[j] || results[j].Latency < 0 || results[j].Latency > fastRecoveryThresholdMs ||
					!fastRecoveryPriority(candidates[j].server, w.config.VerifiedFailover) {
					continue
				}
				picked, result = j, results[j]
				return true
			}
			return false
		}
		err := w.probeVerifiedCandidates(ctx, candidates, !urgent, func(i int, r xkeen.ProbeResult, probeErr error) bool {
			seen[i] = true
			server := candidates[i].server
			server.Latency = -1
			if probeErr == nil && r.OK {
				server.Latency = r.Latency
			}
			w.subscription.UpdateLatencies([]models.Server{server})
			if probeErr == nil && r.OK && !w.acceptableQuality(r) {
				rememberSlow(candidates[i], r.Latency, candidates[i].order)
				if r.Latency >= 0 {
					w.writeLog("[QUALITY] %s слишком медленный: %d мс", server.Name, r.Latency)
				}
				return !urgent || !pickFast()
			}
			if probeErr != nil || !r.OK {
				if !fastOnly {
					w.blacklistServer(server.RawURI)
				}
				return !urgent || !pickFast()
			}
			good[i], results[i] = true, r
			if !urgent {
				picked, result = i, r
				return false
			}
			// During an outage, the first fast preferred result wins.
			// Waiting for a higher-ranked server would leave the VPN offline.
			return !pickFast()
		})
		if err != nil {
			return err
		}
		if picked < 0 && urgent && !fastOnly {
			// No preferred node met the fast threshold. Fall back to the
			// regular quality limit and policy order after the complete scan.
			for i := range candidates {
				if good[i] {
					picked, result = i, results[i]
					break
				}
			}
		}
		if picked < 0 {
			break
		}
		chosen := candidates[picked]
		server, candidate := chosen.server, chosen.outbound
		var measuredSpeed float64
		if urgent {
			remaining := make([]verifiedCandidate, 0, len(candidates)-1)
			for i, item := range candidates {
				if i != picked && (!seen[i] || good[i]) {
					remaining = append(remaining, item)
				}
			}
			candidates = remaining
		} else {
			candidates = candidates[picked+1:]
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !w.IsActive() {
			return fmt.Errorf("автопереключение выключено")
		}
		if err := w.verifiedApplier.ApplyChecked(ctx, candidate, func(confirmed xkeen.ProbeResult) error {
			result = confirmed
			if !w.acceptableQuality(confirmed) {
				if confirmed.OK {
					rememberSlow(chosen, confirmed.Latency, chosen.order)
				}
				server.Latency = confirmed.Latency
				w.subscription.UpdateLatencies([]models.Server{server})
				return fmt.Errorf("задержка после перезапуска %d мс превышает допустимую", confirmed.Latency)
			}
			if checkSpeed && w.liveSpeedProbe != nil {
				mbps, err := w.liveSpeedProbe(ctx)
				if err != nil {
					return fmt.Errorf("скорость после переключения не проверена: %w", err)
				}
				if mbps < float64(w.config.VerifiedFailover.SpeedThresholdMbps) {
					return fmt.Errorf("скорость после переключения %.1f Мбит/с ниже порога", mbps)
				}
				measuredSpeed = mbps
			}
			return nil
		}); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			w.writeLog("[VERIFY] %s не применён: %v", server.Name, err)
			w.blacklistServer(server.RawURI)
			// A pending journal means rollback needs attention: stop this round.
			if err := w.verifiedApplier.Recover(); err != nil {
				return err
			}
			continue
		}
		w.commitVerifiedCandidate(server, candidate, result)
		if measuredSpeed > 0 {
			w.mu.Lock()
			w.lastSpeedMbps = measuredSpeed
			w.lastSpeedCheck = time.Now()
			w.mu.Unlock()
			w.publishStatus()
		}
		w.writeLog("[VERIFY] Переключено и подтверждено: %s", server.Name)
		return nil
	}
	if allowSlowFallback && len(slow) > 0 {
		// Prefer the lowest measured delay, retaining policy order on ties.
		sort.SliceStable(slow, func(i, j int) bool {
			if slow[i].latency != slow[j].latency {
				return slow[i].latency < slow[j].latency
			}
			return slow[i].order < slow[j].order
		})
		for _, item := range slow {
			if ctx.Err() != nil || !w.IsActive() {
				return fmt.Errorf("автопереключение отменено")
			}
			server, candidate := item.candidate.server, item.candidate.outbound
			var confirmed xkeen.ProbeResult
			if err := w.verifiedApplier.ApplyChecked(ctx, candidate, func(r xkeen.ProbeResult) error {
				confirmed = r
				if r.Latency < 0 || r.Latency > 7999 {
					return fmt.Errorf("задержка после перезапуска превышает 7999 мс")
				}
				return nil
			}); err != nil {
				w.writeLog("[VERIFY] Медленный запасной %s не применён: %v", server.Name, err)
				w.blacklistServer(server.RawURI)
				if err := w.verifiedApplier.Recover(); err != nil {
					return err
				}
				continue
			}
			w.commitVerifiedCandidate(server, candidate, confirmed)
			w.writeLog("[VERIFY] Рабочих быстрых серверов нет; подключён медленный запасной %s: %d мс", server.Name, confirmed.Latency)
			return nil
		}
	}
	if higherThan != nil {
		return fmt.Errorf("более приоритетных серверов с допустимым качеством нет; текущее соединение сохранено")
	}
	if fastOnly {
		return fmt.Errorf("приоритетных серверов с задержкой до %d мс пока нет", fastRecoveryThresholdMs)
	}
	return fmt.Errorf("серверов с допустимым качеством по выбранным правилам нет; текущая конфигурация сохранена, попытка будет повторена")
}

func (w *Watchdog) commitVerifiedCandidate(server models.Server, candidate map[string]interface{}, result xkeen.ProbeResult) {
	server.Latency = result.Latency
	w.subscription.UpdateLatencies([]models.Server{server})
	if _, err := w.subscription.SetActiveByRawURI(server.RawURI, server.SourceID); err != nil {
		w.writeLog("[VERIFY] Сервер применён, состояние подписки не сохранено: %v", err)
	}
	w.mu.Lock()
	w.failCount = 0
	w.qualityFailCount = 0
	w.speedFailCount = 0
	w.lastSpeedMbps = 0
	w.lastSpeedCheck = time.Time{}
	w.connected = true
	w.lastLatency = result.Latency
	w.lastCheck = time.Now()
	w.mu.Unlock()
	w.lastVerifiedSwitch = time.Now()
	w.confirmConnection(candidate, w.lastVerifiedSwitch, true)
	w.rememberVerifiedCurrent(candidate)
	w.publishStatus()
}

// RefreshVerified refreshes metadata only, keeping a working active config.
// The same lock serializes refresh, manual selection and automatic failover.
func (w *Watchdog) RefreshVerified(newURL string) ([]models.Server, error) {
	return w.RefreshVerifiedContext(context.Background(), newURL)
}

func (w *Watchdog) RefreshVerifiedContext(ctx context.Context, newURL string) ([]models.Server, error) {
	return w.RefreshVerifiedSourceContext(ctx, 0, newURL)
}

func (w *Watchdog) RefreshVerifiedSourceContext(ctx context.Context, source int, newURL string) ([]models.Server, error) {
	return w.refreshVerifiedSourceContext(ctx, source, newURL, false)
}

func (w *Watchdog) AutoRefreshVerifiedContext(ctx context.Context) ([]models.Server, error) {
	return w.refreshVerifiedSourceContext(ctx, 0, "", true)
}

func (w *Watchdog) refreshVerifiedSourceContext(ctx context.Context, source int, newURL string, automatic bool) ([]models.Server, error) {
	ctx, finish, err := w.lockVerifiedOperation(ctx, !automatic)
	if err != nil {
		return nil, err
	}
	defer finish()
	var servers []models.Server
	if ob, e := xkeen.SingleProxy(w.config.OutboundsFile); e == nil {
		w.rememberVerifiedCurrent(ob)
	}
	hadServers := len(w.subscription.GetServers()) > 0
	if automatic {
		servers, err = w.subscription.AutoRefreshContext(ctx)
	} else if newURL != "" || source == 1 {
		servers, err = w.subscription.UpdateSourceContext(ctx, source, newURL)
	} else {
		servers, err = w.subscription.RefreshContext(ctx)
	}
	if ob, e := xkeen.SingleProxy(w.config.OutboundsFile); e == nil {
		w.rememberVerifiedCurrent(ob)
	}
	if err == nil {
		w.lastVerifiedAttempt = time.Time{}
	}
	if err == nil && newURL != "" && !hadServers && w.config.WatchdogAutoStart {
		w.SetActive(true)
	}
	return servers, err
}

func (w *Watchdog) SelectVerified(ctx context.Context, id int) (*models.Server, error) {
	ctx, finishSelection, err := w.lockVerifiedOperation(ctx, true)
	if err != nil {
		return nil, err
	}
	defer finishSelection()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if xkeen.IsRestarting() {
		return nil, fmt.Errorf("дождитесь завершения перезапуска")
	}
	w.configureVerified()
	if err := w.verifiedApplier.Recover(); err != nil {
		return nil, err
	}
	var chosen *models.Server
	for _, server := range xkeen.PolicyCandidates(w.subscription.GetServers(), w.config.VerifiedFailover) {
		if server.ID == id {
			s := server
			chosen = &s
			break
		}
	}
	if chosen == nil {
		return nil, fmt.Errorf("сервер исключён правилами автоматического выбора")
	}
	return w.selectVerifiedLocked(ctx, chosen)
}

// SelectVerifiedGroup checks all members in parallel and applies the fastest
// reachable member. The panel keeps the regular single-outbound rollback path.
func (w *Watchdog) SelectVerifiedGroup(ctx context.Context, source int, group string) (*models.Server, error) {
	ctx, finishSelection, err := w.lockVerifiedOperation(ctx, true)
	if err != nil {
		return nil, err
	}
	defer finishSelection()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if xkeen.IsRestarting() {
		return nil, fmt.Errorf("дождитесь завершения перезапуска")
	}
	w.configureVerified()
	if err := w.verifiedApplier.Recover(); err != nil {
		return nil, err
	}
	current, err := xkeen.SingleProxy(w.config.OutboundsFile)
	if err != nil {
		return nil, err
	}
	var members []verifiedCandidate
	for _, candidate := range w.verifiedCandidates(current, nil, false) {
		if candidate.server.SourceID == source && xkeen.NumberedGroupName(candidate.server.Name) == group {
			members = append(members, candidate)
		}
	}
	if group == "" || len(members) == 0 {
		return nil, fmt.Errorf("в группе нет разрешённых серверов")
	}
	type reachable struct {
		server  models.Server
		latency int
	}
	var working []reachable
	err = w.probeVerifiedCandidates(ctx, members, false, func(i int, result xkeen.ProbeResult, probeErr error) bool {
		server := members[i].server
		server.Latency = -1
		if probeErr == nil && result.OK && result.Latency >= 0 {
			server.Latency = result.Latency
			working = append(working, reachable{server: server, latency: result.Latency})
		}
		w.subscription.UpdateLatencies([]models.Server{server})
		return true
	})
	if err != nil {
		return nil, err
	}
	if len(working) == 0 {
		return nil, fmt.Errorf("ни один узел группы %s не ответил", group)
	}
	sort.SliceStable(working, func(i, j int) bool { return working[i].latency < working[j].latency })
	var lastErr error
	for _, member := range working {
		if err := w.verifiedApplier.Recover(); err != nil {
			return nil, err
		}
		chosen := member.server
		selected, err := w.selectVerifiedLocked(ctx, &chosen)
		if err == nil {
			return selected, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		lastErr = err
	}
	return nil, fmt.Errorf("узлы группы не подтвердились после переключения: %w", lastErr)
}

func (w *Watchdog) selectVerifiedLocked(ctx context.Context, chosen *models.Server) (*models.Server, error) {
	current, err := xkeen.SingleProxy(w.config.OutboundsFile)
	if err != nil {
		return nil, err
	}
	ob, err := xkeen.OutboundForServer(current, chosen)
	if err != nil {
		return nil, err
	}
	result, err := w.verifiedProbe(ctx, ob)
	if err != nil || !result.OK {
		return nil, fmt.Errorf("VPN-соединение выбранного сервера не подтвердилось")
	}
	if err := w.verifiedApplier.ApplyChecked(ctx, ob, func(confirmed xkeen.ProbeResult) error {
		result = confirmed
		return nil // A deliberate manual choice may be slow; show its quality.
	}); err != nil {
		return nil, err
	}
	w.ClearBlacklist(chosen.RawURI)
	chosen.Latency = result.Latency
	w.subscription.UpdateLatencies([]models.Server{*chosen})
	selected, err := w.subscription.SetActiveByRawURI(chosen.RawURI, chosen.SourceID)
	w.rememberVerifiedCurrent(ob)
	w.manualSlowChoice = result.OK && !w.acceptableQuality(result)
	w.updateVerifiedIdentity(ob)
	w.lastVerifiedSwitch = time.Now()
	w.confirmConnection(ob, w.lastVerifiedSwitch, true)
	w.mu.Lock()
	w.failCount = 0
	w.qualityFailCount = 0
	w.connected = true
	w.lastLatency = result.Latency
	w.lastCheck = time.Now()
	w.mu.Unlock()
	w.publishStatus()
	return selected, err
}

func (w *Watchdog) CheckVerifiedServers(ctx context.Context, emit func(models.Server)) ([]models.Server, error) {
	ctx, finishCheck, err := w.beginVerifiedCheck(ctx)
	if err != nil {
		return nil, err
	}
	defer finishCheck()
	ctx, finishOperation, err := w.lockVerifiedOperation(ctx, false)
	if err != nil {
		return nil, err
	}
	defer finishOperation()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w.configureVerified()
	current, err := xkeen.SingleProxy(w.config.OutboundsFile)
	if err != nil {
		return nil, err
	}
	var checked []models.Server
	candidates := w.verifiedCandidates(current, nil, false)
	err = w.probeVerifiedCandidates(ctx, candidates, false, func(i int, r xkeen.ProbeResult, probeErr error) bool {
		s := candidates[i].server
		s.Latency = -1
		if probeErr == nil && r.OK {
			s.Latency = r.Latency
		}
		checked = append(checked, s)
		w.subscription.UpdateLatencies([]models.Server{s})
		if emit != nil {
			emit(s)
		}
		return true
	})
	return checked, err
}

// LockCoreOperation prevents UI core changes from racing a failover transaction.
func (w *Watchdog) LockCoreOperation() func() {
	finish := w.prioritizeManualSelection()
	w.operationMu.Lock()
	return func() {
		w.operationMu.Unlock()
		finish()
	}
}
