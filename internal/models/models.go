package models

import (
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

// Config is the application configuration (config.yaml).
type Config struct {
	Port             int                    `yaml:"port"`
	DataDir          string                 `yaml:"data_dir"`
	XKeenPath        string                 `yaml:"xkeen_path"`
	OutboundsFile    string                 `yaml:"outbounds_file"`
	CheckInterval    int                    `yaml:"check_interval"`
	CheckURL         string                 `yaml:"check_url"`
	MaxFails         int                    `yaml:"max_fails"`
	LogFile          string                 `yaml:"log_file"`
	VerifiedFailover VerifiedFailoverConfig `yaml:"verified_failover"`

	// XKeen layout. Every field is optional — the panel detects the layout of
	// both the 1.x (S24xray) and 2.x (S05xkeen) installs on startup.
	InitScript    string `yaml:"init_script"` // deprecated: kept so old config.yaml still loads
	XrayConfigDir string `yaml:"xray_config_dir"`
	RoutingFile   string `yaml:"routing_file"`
	MihomoConfig  string `yaml:"mihomo_config"`
	XkeenJSON     string `yaml:"xkeen_json"`
	XrayAPIAddr   string `yaml:"xray_api_addr"`

	// Autopilot: latency probing and server switching
	ProbeTimeoutMs     int  `yaml:"probe_timeout_ms"`
	ProbeConcurrency   int  `yaml:"probe_concurrency"`
	LatencyAutoSwitch  bool `yaml:"latency_auto_switch"`
	LatencyThresholdMs int  `yaml:"latency_threshold_ms"`
	LatencySwitchCount int  `yaml:"latency_switch_count"`
	BlacklistTTLSec    int  `yaml:"blacklist_ttl_sec"`
	WatchdogAutoStart  bool `yaml:"watchdog_auto_start"`

	// Automatic subscription refresh
	SubscriptionRefreshInterval int `yaml:"subscription_refresh_interval"`

	// Cap on pool size: every node is probed by observatory separately
	PoolMaxNodes int `yaml:"pool_max_nodes"`

	// Health probes of real services, used to catch an exit IP a CDN blocks
	// while plain connectivity still works. One service per round, in rotation.
	HealthCheckURLs     []string `yaml:"health_check_urls"`
	HealthCheckEvery    int      `yaml:"health_check_every"`    // раз в N циклов watchdog
	HealthFailThreshold int      `yaml:"health_fail_threshold"` // неудач одного сервиса подряд
	HealthQuorum        int      `yaml:"health_quorum"`         // сколько сервисов должны отвалиться

	// Countries to avoid when switching automatically
	GeoIPPath                string   `yaml:"geoip_path"`
	AutoSwitchAvoidCountries []string `yaml:"auto_switch_avoid_countries"`

	// Trust proxy headers (X-Forwarded-For/Host/Proto). Enable ONLY behind a
	// trusted proxy that rewrites them — otherwise they can be spoofed on the
	// direct :3000 socket.
	TrustProxyHeaders bool `yaml:"trust_proxy_headers"`

	// WebAuthn (passkey). Prefer pinning RPID/origins explicitly; deriving them
	// from request headers is allowed only with trust_proxy_headers: true.
	WebAuthnRPID    string   `yaml:"webauthn_rp_id"`
	WebAuthnRPName  string   `yaml:"webauthn_rp_name"`
	WebAuthnOrigins []string `yaml:"webauthn_origins"`
}

// VerifiedFailoverConfig enables a conservative single-outbound controller.
// CountryPriority is an allowlist as well as an ordered preference.
type VerifiedFailoverConfig struct {
	Enabled               bool     `yaml:"enabled"`
	SourcePriority        string   `yaml:"source_priority"`
	CountryPriority       []string `yaml:"country_priority"`
	AllowOtherCountries   bool     `yaml:"allow_other_countries"`
	PreferredServerNames  []string `yaml:"preferred_server_names"`
	ExcludedServerNames   []string `yaml:"excluded_server_names"`
	ExcludeNameContains   []string `yaml:"exclude_name_contains"`
	BypassMark            int      `yaml:"bypass_mark"`
	ProbeTimeoutSec       int      `yaml:"probe_timeout_sec"`
	ProbeAddr             string   `yaml:"probe_addr"`
	RetryIntervalSec      int      `yaml:"retry_interval_sec"`
	OfflineFailCount      int      `yaml:"offline_fail_count"`
	SpeedEnabled          bool     `yaml:"speed_enabled"`
	SpeedThresholdMbps    int      `yaml:"speed_threshold_mbps"`
	SpeedCheckIntervalSec int      `yaml:"speed_check_interval_sec"`
	QualityEnabled        bool     `yaml:"quality_enabled"`
	QualityThresholdMs    int      `yaml:"quality_threshold_ms"`
	QualityFailCount      int      `yaml:"quality_fail_count"`
	ReturnToPriority      bool     `yaml:"return_to_priority"`
	PriorityCheckSec      int      `yaml:"priority_check_sec"`
}

// DefaultVerifiedFailover also supplies missing fields in older YAML installs.
func DefaultVerifiedFailover() VerifiedFailoverConfig {
	return VerifiedFailoverConfig{SourcePriority: "all", AllowOtherCountries: true, BypassMark: 255,
		ProbeTimeoutSec: 8, ProbeAddr: "127.0.0.1:10086", RetryIntervalSec: 120, OfflineFailCount: 1,
		SpeedEnabled: true, SpeedThresholdMbps: 5, SpeedCheckIntervalSec: 300, QualityEnabled: true,
		QualityThresholdMs: 1500, QualityFailCount: 3, ReturnToPriority: true, PriorityCheckSec: 300}
}

func ValidConnectionSettings(threshold, count, interval int) bool {
	return threshold >= 100 && threshold <= 60000 && count >= 1 && count <= 10 && interval >= 60 && interval <= 86400
}

func ValidSpeedSettings(thresholdMbps, intervalSec int) bool {
	return thresholdMbps >= 1 && thresholdMbps <= 1000 && intervalSec >= 60 && intervalSec <= 3600
}

// AutomationSettings is user-editable in the panel and stored independently
// from installation paths and packet marks. Names survive endpoint rotation.
type AutomationSettings struct {
	Enabled               bool     `json:"enabled"`
	SourcePriority        string   `json:"source_priority"`
	CountryPriority       []string `json:"country_priority"`
	AllowOtherCountries   bool     `json:"allow_other_countries"`
	PreferredServerNames  []string `json:"preferred_server_names"`
	ExcludedServerNames   []string `json:"excluded_server_names"`
	ExcludeNameContains   []string `json:"exclude_name_contains"`
	OfflineFailCount      int      `json:"offline_fail_count"`
	SpeedEnabled          bool     `json:"speed_enabled"`
	SpeedThresholdMbps    int      `json:"speed_threshold_mbps"`
	SpeedCheckIntervalSec int      `json:"speed_check_interval_sec"`
	QualityEnabled        bool     `json:"quality_enabled"`
	QualityThresholdMs    int      `json:"quality_threshold_ms"`
	QualityFailCount      int      `json:"quality_fail_count"`
	ReturnToPriority      bool     `json:"return_to_priority"`
	PriorityCheckSec      int      `json:"priority_check_sec"`
}

// User is the panel account (data/user.json).
type User struct {
	Username     string    `json:"username"`
	PasswordHash string    `json:"password_hash"`
	JWTSecret    string    `json:"jwt_secret"`
	CreatedAt    time.Time `json:"created_at"`

	WebAuthnID  []byte                `json:"webauthn_id,omitempty"`
	Credentials []webauthn.Credential `json:"credentials,omitempty"`
}

// Server is one entry of the subscription.
type Server struct {
	ID                int       `json:"id"`
	SourceID          int       `json:"source_id"`
	GroupName         string    `json:"group_name,omitempty"`
	Name              string    `json:"name"`
	Address           string    `json:"address"`
	Port              int       `json:"port"`
	Protocol          string    `json:"protocol"`
	Active            bool      `json:"active"`
	Latency           int       `json:"latency_ms"`
	RawURI            string    `json:"raw_uri,omitempty"`
	LastChecked       time.Time `json:"last_checked,omitempty"`
	Country           string    `json:"country,omitempty"`
	CountryOverride   string    `json:"country_override,omitempty"`
	AutomaticEligible *bool     `json:"automatic_eligible,omitempty"`
	ExclusionReason   string    `json:"exclusion_reason,omitempty"`
}

// SubscriptionData is the stored subscription (data/subscription.json).
type SubscriptionData struct {
	URL                       string    `json:"url"`
	Name                      string    `json:"name,omitempty"`
	DetectedName              string    `json:"detected_name,omitempty"`
	LastUpdated               time.Time `json:"last_updated"`
	Suspended                 bool      `json:"suspended,omitempty"`
	SuspensionReason          string    `json:"suspension_reason,omitempty"`
	SecondaryURL              string    `json:"secondary_url,omitempty"`
	SecondaryName             string    `json:"secondary_name,omitempty"`
	SecondaryDetectedName     string    `json:"secondary_detected_name,omitempty"`
	SecondaryLastUpdated      time.Time `json:"secondary_last_updated,omitempty"`
	SecondarySuspended        bool      `json:"secondary_suspended,omitempty"`
	SecondarySuspensionReason string    `json:"secondary_suspension_reason,omitempty"`
	Servers                   []Server  `json:"servers"`
	ActiveID                  int       `json:"active_id"`
}

// Status is the connection status reported to the UI.
type Status struct {
	VerifiedFailover    bool       `json:"verified_failover"`
	CountryPriority     []string   `json:"country_priority,omitempty"`
	AllowOtherCountries bool       `json:"allow_other_countries"`
	ExcludedNames       []string   `json:"excluded_names,omitempty"`
	Connected           bool       `json:"connected"`
	QualityDegraded     bool       `json:"quality_degraded"`
	QualityThresholdMs  int        `json:"quality_threshold_ms"`
	XrayRunning         bool       `json:"xray_running"`
	Restarting          bool       `json:"restarting"`
	CurrentServer       string     `json:"current_server"`
	CurrentSourceID     *int       `json:"current_source_id,omitempty"`
	Protocol            string     `json:"protocol"`
	Latency             int        `json:"latency_ms"`
	SpeedMbps           float64    `json:"speed_mbps"`
	SpeedDegraded       bool       `json:"speed_degraded"`
	LastSpeedCheck      *time.Time `json:"last_speed_check,omitempty"`
	Uptime              string     `json:"uptime"`
	ConnectedSince      *time.Time `json:"connected_since,omitempty"`
	UptimeSeconds       int64      `json:"uptime_seconds"`
	LastCheck           time.Time  `json:"last_check"`
	WatchdogActive      bool       `json:"watchdog_active"`

	// XKeen runtime: proxy core (xray/mihomo), proxying mode (TProxy/Hybrid/…),
	// version and layout generation.
	Core         string `json:"core"`
	Mode         string `json:"mode"`
	XKeenVersion string `json:"xkeen_version"`
	Generation   int    `json:"generation"`
}

// SetupRequest starts the initial account setup.
type SetupRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// LoginRequest is a login attempt.
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// SelectServerRequest selects a server.
type SelectServerRequest struct {
	ID        int    `json:"id"`
	Source    int    `json:"source,omitempty"`
	GroupName string `json:"group_name,omitempty"`
}

// SetCountryRequest overrides a server's country by hand.
type SetCountryRequest struct {
	ID      int    `json:"id"`
	Country string `json:"country"`
}

// UpdateSubscriptionRequest sets the subscription URL.
type UpdateSubscriptionRequest struct {
	URL    string `json:"url"`
	Source int    `json:"source"`
}

type RenameSubscriptionRequest struct {
	Source int    `json:"source"`
	Name   string `json:"name"`
}
