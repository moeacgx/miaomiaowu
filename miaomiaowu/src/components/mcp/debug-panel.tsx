import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import {
  refreshSubscription,
  requestID,
  run,
  showError,
  type KeyInfo,
} from './client'
import { SubscriptionOverridePanel } from './subscription-override'

const kinds = {
  template: 'Clash 模板',
  rule: '自定义规则',
  collection: '代理集合',
  subscription_override: '订阅覆写',
}
type Kind = keyof typeof kinds
type Item = { name: string; type: string; target: string }
type Document = {
  content: string
  version: string
  sources?: Record<string, string>
  mode?: string
  enabled?: boolean
}
type Subscription = { id: number; name: string; template: string }
type Preview = {
  preview: string
  message: string
  diff: { line: number; removed: string[]; added: string[] }
  subscriptions: Subscription[]
}
type Trace = {
  rule?: string
  line?: number
  policy?: string
  uncertain: boolean
  note: string
}

function TracePanel({ id, target }: { id: string; target: string }) {
  const [domain, setDomain] = useState('www.youtube.com')
  const [trace, setTrace] = useState<Trace>()
  const [busy, setBusy] = useState(false)
  async function analyze() {
    setBusy(true)
    setTrace(undefined)
    try {
      setTrace(await run<Trace>(id, 'mmw_route_trace', { target, domain }))
    } catch (error) {
      showError(error)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className='space-y-3 border-b pb-4'>
      <div className='flex gap-2'>
        <Input
          aria-label='查询域名'
          disabled={busy}
          value={domain}
          onChange={(e) => {
            setDomain(e.target.value)
            setTrace(undefined)
          }}
        />
        <Button
          variant='outline'
          disabled={busy || !domain.trim()}
          onClick={analyze}
        >
          分析已保存的分流
        </Button>
      </div>
      {trace && (
        <div className='bg-muted space-y-1 p-3 text-sm'>
          {trace.rule && (
            <>
              <strong>
                {trace.uncertain ? '候选' : '命中'} · 第 {trace.line} 条 →{' '}
                {trace.policy}
              </strong>
              <code className='block break-all'>{trace.rule}</code>
            </>
          )}
          <p>{trace.note}</p>
        </div>
      )}
    </div>
  )
}

function DocumentEditor({
  current,
  kind,
  target,
}: {
  current: KeyInfo
  kind: Exclude<Kind, 'subscription_override'>
  target: string
}) {
  const prefix = `mmw_${kind}_`
  const [text, setText] = useState<string>()
  const [preview, setPreview] = useState<Preview>()
  const [saved, setSaved] = useState(false)
  const [busy, setBusy] = useState(false)
  const [request, setRequest] = useState('')
  const [refreshed, setRefreshed] = useState<number[]>([])
  const doc = useQuery({
    queryKey: ['mcp-document', current.id, kind, target],
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
    queryFn: () => run<Document>(current.id, prefix + 'get', { target }),
  })
  if (!doc.data)
    return doc.isError ? (
      <Button onClick={() => doc.refetch()}>重新读取内容</Button>
    ) : (
      <p>读取中…</p>
    )
  const data = doc.data
  const input = { target, version: data.version, content: text ?? data.content }
  async function check() {
    setBusy(true)
    setPreview(undefined)
    try {
      const result = await run<Preview>(current.id, prefix + 'preview', input)
      setRequest(requestID())
      setPreview(result)
    } catch (error) {
      showError(error)
    } finally {
      setBusy(false)
    }
  }
  async function save() {
    if (!preview) return
    setBusy(true)
    try {
      await run(current.id, prefix + 'save', {
        ...input,
        preview: preview.preview,
        request_id: request,
      })
      setSaved(true)
      toast.success(
        kind === 'rule'
          ? '已保存，启用的覆写规则在下次拉取时应用'
          : '已保存，关联订阅可单独刷新'
      )
    } catch (error) {
      showError(error)
    } finally {
      setBusy(false)
    }
  }
  async function refresh(id: number) {
    setBusy(true)
    try {
      await refreshSubscription(current.id, id, request)
      setRefreshed((ids) => [...ids, id])
    } catch (error) {
      showError(error)
    } finally {
      setBusy(false)
    }
  }
  async function reload() {
    setBusy(true)
    const result = await doc.refetch()
    if (result.isSuccess) {
      setText(undefined)
      setPreview(undefined)
      setSaved(false)
      setRefreshed([])
    } else showError(result.error)
    setBusy(false)
  }
  return (
    <div className='min-w-0 space-y-4 text-sm'>
      {kind === 'template' && (
        <TracePanel key={String(saved)} id={current.id} target={target} />
      )}
      {data.mode && (
        <p>
          处理模式 {data.mode} {data.enabled === false && ' · 规则已停用'}
        </p>
      )}
      {data.sources && (
        <p>
          可用来源 ·{' '}
          {Object.entries(data.sources)
            .map(([id, name]) => `${id} → ${name}`)
            .join('，')}
        </p>
      )}
      <Textarea
        aria-label='YAML 内容'
        spellCheck={false}
        readOnly={busy || saved}
        className='h-72 resize-y overflow-auto font-mono text-xs whitespace-pre'
        value={input.content}
        onChange={(e) => {
          setText(e.target.value)
          setPreview(undefined)
        }}
      />
      <div className='flex flex-wrap items-center gap-2'>
        {!saved && (
          <Button
            disabled={
              busy || !input.content.trim() || input.content === data.content
            }
            onClick={check}
          >
            校验并预览
          </Button>
        )}
        <Button variant='outline' disabled={busy} onClick={reload}>
          {saved ? '继续编辑' : '放弃改动并重读'}
        </Button>
        {!current.scopes.includes(kind) && (
          <span>当前密钥仅可预览此类改动</span>
        )}
      </div>
      {preview && (
        <div className='space-y-3 border-t pt-4'>
          <strong>
            {saved ? '已保存' : preview.message} · 从第 {preview.diff.line} 行起
          </strong>
          <div className='bg-muted max-h-72 overflow-auto font-mono text-xs'>
            {preview.diff.removed.map((line, i) => (
              <pre
                key={i}
                className='bg-red-500/10 px-3 py-1 text-red-800 dark:text-red-300'
              >
                − {line}
              </pre>
            ))}
            {preview.diff.added.map((line, i) => (
              <pre
                key={i}
                className='bg-emerald-500/10 px-3 py-1 text-emerald-800 dark:text-emerald-300'
              >
                + {line}
              </pre>
            ))}
          </div>
          <p>关联订阅 · {preview.subscriptions.length} 个</p>
          {preview.subscriptions.map((sub) => (
            <div
              key={sub.id}
              className='flex flex-wrap items-center justify-between gap-2'
            >
              <span>{sub.name}</span>
              {saved &&
                /[.]ya?ml$/i.test(sub.template) &&
                current.scopes.includes('refresh') && (
                  <Button
                    size='sm'
                    variant='outline'
                    disabled={busy || refreshed.includes(sub.id)}
                    onClick={() => refresh(sub.id)}
                  >
                    {refreshed.includes(sub.id) ? '已刷新' : '重新生成订阅'}
                  </Button>
                )}
            </div>
          ))}
          {!saved && current.scopes.includes(kind) && (
            <Button disabled={busy} onClick={save}>
              确认保存{kinds[kind]}
            </Button>
          )}
        </div>
      )}
    </div>
  )
}

export function DebugPanel({ current }: { current: KeyInfo }) {
  const [kind, setKind] = useState<Kind>('template')
  const [target, setTarget] = useState('')
  const items = useQuery({
    queryKey: ['mcp-items', current.id, kind],
    gcTime: 0,
    retry: false,
    queryFn: async () => {
      if (kind !== 'subscription_override') {
        return run<Item[]>(current.id, `mmw_${kind}_list`)
      }
      const subscriptions = await run<Subscription[]>(
        current.id,
        'mmw_subscription_list'
      )
      return subscriptions.map(({ id, name, template }) => ({
        target: String(id),
        name: `#${id} ${name}`,
        type: template,
      }))
    },
  })
  return (
    <Card className='min-w-0'>
      <CardHeader>
        <CardTitle>调试预览</CardTitle>
        <p className='text-muted-foreground text-sm'>
          使用「{current.name}
          」的权限。仅在确认保存时写入，切换对象会丢弃未保存的编辑。
        </p>
      </CardHeader>
      <CardContent className='min-w-0 space-y-4'>
        <div className='grid gap-3 sm:grid-cols-[10rem_1fr]'>
          <Select
            value={kind}
            onValueChange={(v) => {
              setKind(v as Kind)
              setTarget('')
            }}
          >
            <SelectTrigger className='w-full' aria-label='对象类型'>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {Object.entries(kinds).map(([id, name]) => (
                <SelectItem key={id} value={id}>
                  {name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select
            value={target}
            onValueChange={setTarget}
            disabled={!items.data?.length}
          >
            <SelectTrigger className='w-full min-w-0' aria-label='调试对象'>
              <SelectValue
                placeholder={
                  items.isError
                    ? '读取列表失败'
                    : items.data?.length === 0
                      ? '暂无可用对象'
                      : '请选择调试对象'
                }
              />
            </SelectTrigger>
            <SelectContent>
              {items.data?.map((item) => (
                <SelectItem key={item.target} value={item.target}>
                  {item.name} · {item.type}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        {target &&
          (kind === 'subscription_override' ? (
            <SubscriptionOverridePanel
              key={target}
              current={current}
              id={Number(target)}
            />
          ) : (
            <DocumentEditor
              key={kind + target}
              current={current}
              kind={kind}
              target={target}
            />
          ))}
      </CardContent>
    </Card>
  )
}
