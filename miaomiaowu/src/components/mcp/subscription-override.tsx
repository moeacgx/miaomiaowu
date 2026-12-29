import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import {
  refreshSubscription,
  requestID,
  run,
  showError,
  type KeyInfo,
} from './client'

const modes = {
  off: '已关闭',
  all_enabled: '全部已启用项（空列表）',
  selected: '指定项',
}
type Mode = keyof typeof modes
type OverrideState = {
  auto_sync_custom_rules: boolean
  selected_custom_rule_ids: number[]
  selected_override_script_ids: number[]
  rule_mode: Mode
  post_fetch_script_mode: Mode
}
type OverrideDocument = OverrideState & {
  name: string
  template: string
  version: string
}
type OverridePreview = {
  before: OverrideState
  after: OverrideState
  preview: string
}

function selection(mode: Mode, ids: number[]) {
  return ids.length ? modes[mode] + ' · 编号 ' + ids.join('、') : modes[mode]
}

function OverrideSummary({
  title,
  state,
}: {
  title: string
  state: OverrideState
}) {
  return (
    <div className='bg-muted min-w-0 space-y-1 p-3 break-words'>
      <strong>{title}</strong>
      <p>自动覆写 · {state.auto_sync_custom_rules ? '开启' : '关闭'}</p>
      <p>
        自定义规则 · {selection(state.rule_mode, state.selected_custom_rule_ids)}
      </p>
      <p>
        覆写脚本 ·{' '}
        {state.post_fetch_script_mode === 'all_enabled'
          ? '全部已启用的获取后脚本（空列表）'
          : selection(
              state.post_fetch_script_mode,
              state.selected_override_script_ids
            )}
      </p>
    </div>
  )
}

export function SubscriptionOverridePanel({
  current,
  id,
}: {
  current: KeyInfo
  id: number
}) {
  const queryClient = useQueryClient()
  const doc = useQuery({
    queryKey: ['mcp-subscription-override', current.id, id],
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
    queryFn: () =>
      run<OverrideDocument>(current.id, 'mmw_subscription_override_get', { id }),
  })
  const preview = useMutation({
    mutationFn: async (version: string) => {
      const input = { id, mode: 'off', version }
      const result = await run<OverridePreview>(
        current.id,
        'mmw_subscription_override_preview',
        input
      )
      return {
        before: result.before,
        after: result.after,
        saveArgs: { ...input, preview: result.preview, request_id: requestID() },
      }
    },
    onError: showError,
  })
  const save = useMutation({
    mutationFn: (args: object) =>
      run(current.id, 'mmw_subscription_override_save', args),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['subscribe-files'] })
    },
    onError: showError,
  })
  const refresh = useMutation({
    mutationFn: (request: string) => refreshSubscription(current.id, id, request),
    onError: showError,
  })
  function reload() {
    preview.reset()
    save.reset()
    refresh.reset()
    void doc.refetch()
  }

  if (doc.isFetching) return <p>读取中…</p>
  if (!doc.data || doc.isError) {
    return <Button onClick={reload}>重新读取订阅覆写</Button>
  }
  const data = doc.data
  const result = preview.data
  const busy = preview.isPending || save.isPending || refresh.isPending
  const canSave = current.scopes.includes('subscription_override')
  const hasOverrides =
    data.auto_sync_custom_rules ||
    data.selected_custom_rule_ids.length > 0 ||
    data.selected_override_script_ids.length > 0
  return (
    <div className='min-w-0 space-y-3 text-sm'>
      <p className='break-all'>
        #{id} {data.name} · {data.template}
      </p>
      <div className='grid gap-3 sm:grid-cols-2'>
        <OverrideSummary
          title={save.isSuccess ? '保存前' : '当前设置'}
          state={result?.before ?? data}
        />
        {result && (
          <OverrideSummary
            title={save.isSuccess ? '保存后' : '关闭后'}
            state={result.after}
          />
        )}
      </div>
      {save.isSuccess ? (
        <p role='status'>已关闭 #{id} 的覆写，客户端下次拉取时生效。</p>
      ) : result ? (
        <p>关闭 #{id} 的自动覆写并清空选择，保留共享规则、脚本和绑定模板。</p>
      ) : null}
      <div className='flex flex-wrap items-center gap-2'>
        {hasOverrides && !result && (
          <Button disabled={busy} onClick={() => preview.mutate(data.version)}>
            {data.auto_sync_custom_rules ? '预览关闭覆写' : '预览清空选择'}
          </Button>
        )}
        {result && !save.isSuccess && canSave && (
          <Button disabled={busy} onClick={() => save.mutate(result.saveArgs)}>
            确认保存到 #{id}
          </Button>
        )}
        {result && save.isSuccess && current.scopes.includes('refresh') && (
          <Button
            disabled={busy || refresh.isSuccess}
            onClick={() => refresh.mutate(result.saveArgs.request_id)}
          >
            {refresh.isSuccess ? '已刷新' : '只刷新 #' + id}
          </Button>
        )}
        <Button variant='outline' disabled={busy} onClick={reload}>
          重新读取
        </Button>
        {hasOverrides && !canSave && <span>当前密钥仅可预览此类改动</span>}
      </div>
    </div>
  )
}
