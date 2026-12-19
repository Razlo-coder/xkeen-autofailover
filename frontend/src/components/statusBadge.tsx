import { cn } from '@/lib/utils'

export function StatusBadge({
    connected,
    xrayRunning,
    watchdogActive,
    latency,
    qualityDegraded = false,
    speedMbps = 0,
    speedDegraded = false,
}: {
    connected: boolean
    xrayRunning: boolean
    watchdogActive: boolean | undefined
    latency: number
    qualityDegraded?: boolean
    speedMbps?: number
    speedDegraded?: boolean
}) {
    return (
        <div className='flex flex-wrap items-center gap-3'>
            {/* Статус xray-процесса */}
            <div className='flex items-center gap-1.5'>
                <div
                    className={cn(
                        'w-2 h-2 rounded-full',
                        xrayRunning
                            ? 'bg-emerald-500 shadow-[0_0_6px_rgba(16,185,129,0.6)]'
                            : 'bg-destructive shadow-[0_0_6px_rgba(239,68,68,0.5)]',
                    )}
                />
                <span className='text-xs text-muted-foreground'>
                    {xrayRunning ? 'xray' : 'xray off'}
                </span>
            </div>

            {/* Статус соединения */}
            <div className='flex items-center gap-1.5'>
                <div
                    className={cn(
                        'w-2 h-2 rounded-full',
                        connected && qualityDegraded
                            ? 'bg-amber-500'
                            : connected
                              ? 'bg-emerald-500 shadow-[0_0_6px_rgba(16,185,129,0.6)]'
                              : 'bg-zinc-500',
                    )}
                />
                <span
                    className={cn(
                        'text-xs',
                        connected && qualityDegraded
                            ? 'text-amber-400'
                            : 'text-muted-foreground',
                    )}
                >
                    {connected
                        ? qualityDegraded
                            ? 'высокая задержка'
                            : 'online'
                        : 'offline'}
                </span>
                {connected && latency > 0 && (
                    <span
                        className={cn(
                            'text-xs',
                            latency <= 300
                                ? 'text-emerald-400'
                                : latency < 500
                                  ? 'text-amber-400'
                                  : 'text-red-400',
                        )}
                    >
                        {latency} мс
                    </span>
                )}
            </div>
            {connected && speedMbps > 0 && (
                <span className={cn('text-xs', speedDegraded ? 'text-amber-400' : 'text-emerald-400')}>
                    ↓ {speedMbps.toFixed(1)} Мбит/с{speedDegraded ? ' · низкая скорость' : ''}
                </span>
            )}
            <span
                role='status'
                title='Watchdog — автоматическая замена сервера при сбое VPN'
                className={cn(
                    'inline-flex items-center gap-1.5 text-xs text-muted-foreground',
                    watchdogActive === false &&
                        'rounded-md bg-amber-500/10 px-2 py-0.5 font-medium text-amber-800 dark:text-amber-300',
                )}
            >
                <span
                    aria-hidden='true'
                    className={cn(
                        'size-2 shrink-0 rounded-full',
                        watchdogActive === undefined
                            ? 'bg-zinc-500'
                            : watchdogActive
                              ? 'bg-emerald-500'
                              : 'bg-amber-500',
                    )}
                />
                {watchdogActive === undefined
                    ? 'Автовосстановление — нет данных'
                    : watchdogActive
                      ? 'Автовосстановление вкл.'
                      : 'Автовосстановление выкл.'}
            </span>
        </div>
    )
}
