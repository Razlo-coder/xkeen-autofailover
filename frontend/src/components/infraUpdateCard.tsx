import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { api } from '@/lib/api'

type ComponentState = {
    supported: boolean
    reason?: string
    updating: boolean
    apply_error?: string
}

type InfraState = {
    xkeen: ComponentState & {
        current: string
        latest?: { tag: string }
        available: boolean
        check_error?: string
    }
    geo: ComponentState & {
        files: number
        updated_at: string
        schedule?: string
    }
}

export function InfraUpdateCard() {
    const qc = useQueryClient()
    const state = useQuery({
        queryKey: ['infra-update'],
        queryFn: () => api.get<InfraState>('/api/infra-update'),
        refetchInterval: ({ state: { data } }) =>
            data?.xkeen.updating || data?.geo.updating ? 2000 : false,
    })
    const action = useMutation({
        mutationFn: (path: 'check' | 'xkeen/apply' | 'geo/apply') =>
            api.post<InfraState>(`/api/infra-update/${path}`),
        onSuccess: () => qc.invalidateQueries({ queryKey: ['infra-update'] }),
    })
    const { xkeen, geo } = state.data ?? {}
    const busy = action.isPending || xkeen?.updating || geo?.updating

    return (
        <Card>
            <CardHeader className='pb-3'>
                <CardTitle className='text-base'>XKeen и геобазы</CardTitle>
            </CardHeader>
            <CardContent className='space-y-4 text-sm'>
                {state.isLoading && <p>Загружаю версии…</p>}
                {state.error && <p className='text-destructive'>{state.error.message}</p>}
                {xkeen && (
                    <section className='space-y-2' aria-label='XKeen'>
                        <p>XKeen <strong>{xkeen.current || 'версия неизвестна'}</strong>
                            {xkeen.latest && <> · последняя версия {xkeen.latest.tag}</>}
                        </p>
                        {xkeen.reason && <p className='text-muted-foreground'>{xkeen.reason}</p>}
                        {xkeen.updating && <p role='status'>Обновляю XKeen…</p>}
                        {(xkeen.apply_error || xkeen.check_error) && (
                            <p className='text-destructive'>{xkeen.apply_error || xkeen.check_error}</p>
                        )}
                        <div className='flex flex-wrap gap-2'>
                            <Button size='sm' variant='outline' disabled={busy || !xkeen.supported} onClick={() => action.mutate('check')}>
                                Проверить версию XKeen
                            </Button>
                            {xkeen.available && (
                                <Button size='sm' disabled={busy} onClick={() => action.mutate('xkeen/apply')}>
                                    Обновить XKeen
                                </Button>
                            )}
                        </div>
                    </section>
                )}
                {geo && (
                    <section className='space-y-2 border-t pt-3' aria-label='GeoIP и GeoSite'>
                        <p>GeoIP / GeoSite
                            {geo.files > 0 && <> · {new Date(geo.updated_at).toLocaleString('ru-RU')}</>}
                        </p>
                        {geo.schedule && <p className='text-muted-foreground'>Расписание XKeen: {geo.schedule}</p>}
                        {geo.reason && <p className='text-muted-foreground'>{geo.reason}</p>}
                        {geo.updating && <p role='status'>Обновляю геобазы…</p>}
                        {geo.apply_error && <p className='text-destructive'>{geo.apply_error}</p>}
                        <Button size='sm' variant='outline' disabled={busy || !geo.supported} onClick={() => action.mutate('geo/apply')}>
                            Обновить геобазы
                        </Button>
                    </section>
                )}
                {(xkeen?.available || geo?.supported) && (
                    <p className='text-muted-foreground'>Во время установки VPN может временно прерваться.</p>
                )}
                {action.error && <p role='alert' className='text-destructive'>{action.error.message}</p>}
            </CardContent>
        </Card>
    )
}
