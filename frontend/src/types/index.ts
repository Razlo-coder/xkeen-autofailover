export type Server = {
    id: number
    source_id: number
    group_name?: string
    name: string
    address: string
    port: number
    protocol: 'vless' | 'vmess' | 'trojan' | 'shadowsocks'
    active: boolean
    latency_ms: number
    country?: string
    country_override?: string
    last_checked?: string
    automatic_eligible?: boolean
    exclusion_reason?: string
}

export type AutomationSettings = {
    enabled: boolean
    source_priority: 'all' | 'first' | 'second'
    country_priority: string[]
    allow_other_countries: boolean
    preferred_server_names: string[]
    excluded_server_names: string[]
    exclude_name_contains: string[]
    offline_fail_count: number
    speed_enabled: boolean
    speed_threshold_mbps: number
    speed_check_interval_sec: number
    quality_enabled: boolean
    quality_threshold_ms: number
    quality_fail_count: number
    return_to_priority: boolean
    priority_check_sec: number
}

export type Status = {
    verified_failover?: boolean
    country_priority?: string[]
    allow_other_countries?: boolean
    excluded_names?: string[]
    connected: boolean
    quality_degraded?: boolean
    quality_threshold_ms?: number
    xray_running: boolean
    restarting: boolean
    current_server: string
    current_source_id?: number
    protocol: string
    latency_ms: number
    speed_mbps?: number
    speed_degraded?: boolean
    last_speed_check?: string
    uptime: string
    connected_since?: string
    uptime_seconds?: number
    last_check: string
    watchdog_active: boolean
    core: 'xray' | 'mihomo'
    mode: string
    xkeen_version: string
    generation: number
}

export type PoolStatus = {
    mode: 'single' | 'pool'
    core: string
    balancer_tag?: string
    pool_tags?: string[]
    proxy_tags?: string[]
    pinned_tag?: string
    current_tag?: string
    api_available?: boolean
}

export type PoolSyncResult = {
    success: boolean
    changed: boolean
    added?: string[]
    removed?: string[]
    replaced?: string[]
    live: boolean
    restarting: boolean
}

export type SettingsResponse = {
    path: string
    settings: Record<string, any>
}

export type ListResponse = {
    path: string
    kind: 'ports' | 'ips'
    content: string
}

export type SelfTestResult = {
    success: boolean
    core: string
    output: string
    error?: string
}

export type SubscriptionInfo = {
    url: string
    last_updated: string
    server_count: number
    sources: {
        id: number
        name: string
        detected_name: string
        custom_name: string
        url: string
        last_updated: string
        server_count: number
        suspended?: boolean
        suspension_reason?: string
    }[]
}

export type AuthStatus = {
    setup_required: boolean
    passkey_enabled?: boolean
}

export type TokenResponse = {
    token: string
}

export type ApiError = {
    error: string
}
