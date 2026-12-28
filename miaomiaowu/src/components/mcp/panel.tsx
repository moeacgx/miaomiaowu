import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Copy, KeyRound, RefreshCw } from 'lucide-react'
import { toast } from 'sonner'
import { api } from '@/lib/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  active,
  copy,
  path,
  run,
  scopeLabels,
  showError,
  type Catalog,
  type KeyInfo,
  type Scope,
} from './client'
import { DebugPanel } from './debug-panel'

const sections = ['MCP 接入', '调用密钥', '调试预览', '工具参考', '调用记录']
const clients = ['Codex', 'Cursor', 'Kettu'] as const
const endpoint = new URL(
  '/mcp',
  new URL(api.defaults.baseURL || '/', location.href)
).href
const clientConfig = {
  Codex: {
    target: '~/.codex/config.toml',
    text: `[mcp_servers.miaomiaowu]
url = "${endpoint}"
bearer_token_env_var = "MMW_MCP_KEY"`,
  },
  Cursor: {
    target: '~/.cursor/mcp.json',
    text: JSON.stringify(
      {
        mcpServers: {
          miaomiaowu: {
            url: endpoint,
            headers: { Authorization: 'Bearer ${env:MMW_MCP_KEY}' },
          },
        },
      },
      null,
      2
    ),
  },
  Kettu: {
    target: 'MCP 服务 → 添加服务',
    text: JSON.stringify(
      {
        mcpServers: {
          miaomiaowu: {
            url: endpoint,
            headers: { Authorization: 'Bearer ${MMW_MCP_KEY}' },
          },
        },
      },
      null,
      2
    ),
  },
}

type Editor = { key?: KeyInfo; remove?: boolean }

function KeyDialog({
  editor,
  scopes,
  close,
  saved,
}: {
  editor: Editor
  scopes: Scope[]
  close: () => void
  saved: (id: string) => void
}) {
  const item = editor.key
  const [name, setName] = useState(item?.name ?? '')
  const [selected, setSelected] = useState(item?.scopes ?? scopes)
  const [days, setDays] = useState(item ? '0' : '30')
  const [secret, setSecret] = useState('')
  const [busy, setBusy] = useState(false)
  async function submit() {
    setBusy(true)
    try {
      const response = await api.request<{ secret: string }>({
        url: path + '/keys',
        method: editor.remove ? 'DELETE' : item ? 'PUT' : 'POST',
        data: {
          id: item?.id,
          name,
          days: Number(days),
          scopes: selected,
          enabled: item?.enabled ?? true,
        },
      })
      const value = response.data.secret
      saved(value ? value.split('.')[0] : (item?.id ?? ''))
      if (value) setSecret(value)
      else close()
    } catch (error) {
      showError(error)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy && !secret) close()
      }}
    >
      <DialogContent className='max-h-[90vh] overflow-auto'>
        <DialogHeader>
          <DialogTitle>
            {secret
              ? '保存调用密钥'
              : editor.remove
                ? '撤销密钥'
                : item
                  ? '编辑密钥'
                  : '创建调用密钥'}
          </DialogTitle>
          <DialogDescription>
            {secret
              ? '密钥仅显示一次。请保存到客户端的 MMW_MCP_KEY 环境变量。'
              : editor.remove
                ? `撤销后，使用「${item?.name}」的客户端将无法继续调用。`
                : '密钥绑定当前管理员。默认全选，可按需关闭写权限。'}
          </DialogDescription>
        </DialogHeader>
        {secret ? (
          <>
            <code className='bg-muted p-3 break-all select-all'>{secret}</code>
            <div className='flex flex-wrap justify-end gap-2'>
              <Button variant='outline' onClick={() => copy(secret)}>
                复制密钥
              </Button>
              <Button onClick={close}>已保存</Button>
            </div>
          </>
        ) : (
          <>
            {!editor.remove && (
              <>
                <label className='space-y-2'>
                  名称
                  <Input
                    value={name}
                    maxLength={40}
                    placeholder='例如，本地 Codex'
                    onChange={(e) => setName(e.target.value)}
                  />
                </label>
                <Select value={days} onValueChange={setDays}>
                  <SelectTrigger className='w-full' aria-label='有效期'>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {item && <SelectItem value='0'>保留原到期时间</SelectItem>}
                    {['7', '30', '90'].map((d) => (
                      <SelectItem key={d} value={d}>
                        从现在起 {d} 天
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <div className='grid gap-3 sm:grid-cols-2'>
                  {scopes.map((scope) => (
                    <label key={scope} className='flex items-center gap-2'>
                      <Checkbox
                        checked={selected.includes(scope)}
                        disabled={scope === 'read'}
                        onCheckedChange={(v) =>
                          setSelected(
                            v === true
                              ? [...selected, scope]
                              : selected.filter((s) => s !== scope)
                          )
                        }
                      />
                      {scopeLabels[scope]}
                    </label>
                  ))}
                </div>
              </>
            )}
            <div className='flex justify-end gap-2'>
              <Button variant='outline' disabled={busy} onClick={close}>
                取消
              </Button>
              <Button
                variant={editor.remove ? 'destructive' : 'default'}
                disabled={busy || !name.trim()}
                onClick={submit}
              >
                {editor.remove ? '确认撤销' : item ? '保存' : '创建并查看密钥'}
              </Button>
            </div>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}

function Setup({ current, debug }: { current?: KeyInfo; debug: () => void }) {
  const [client, setClient] = useState<(typeof clients)[number]>('Codex')
  const [identity, setIdentity] = useState('')
  const config = clientConfig[client]
  async function verify() {
    if (!current) return
    setIdentity('')
    try {
      const result = await run<{ account: string; tools: string[] }>(
        current.id,
        'mmw_context'
      )
      setIdentity(`${result.account} · 已授权 ${result.tools.length} 个工具`)
    } catch (error) {
      showError(error)
    }
  }
  return (
    <div className='grid items-start gap-4 md:grid-cols-2'>
      <div className='grid min-w-0 gap-4'>
        <Card>
          <CardHeader>
            <CardTitle>接入步骤</CardTitle>
          </CardHeader>
          <CardContent className='space-y-4 text-sm'>
            <ol className='marker:text-primary list-decimal space-y-3 pl-5 marker:font-bold'>
              <li>
                创建调用密钥，在客户端设置环境变量{' '}
                <code className='select-all'>MMW_MCP_KEY</code>。
              </li>
              <li>复制 {client} 配置并保存，重启客户端。</li>
              <li>
                让 Agent 调用 <code>mmw_context</code>，核对账号与可用工具。
              </li>
            </ol>
            <Button
              variant='outline'
              size='sm'
              disabled={!current}
              onClick={verify}
            >
              检查密钥权限
            </Button>
            {identity && <p role='status'>{identity}</p>}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>MCP 地址</CardTitle>
          </CardHeader>
          <CardContent className='space-y-3'>
            <code className='bg-muted block p-3 text-sm break-all select-all'>
              {endpoint}
            </code>
            <Button size='sm' variant='outline' onClick={() => copy(endpoint)}>
              <Copy />
              复制地址
            </Button>
            <p className='text-muted-foreground text-xs'>
              Streamable HTTP · 远程接入请使用客户端可访问的 HTTPS 地址。
            </p>
          </CardContent>
        </Card>
      </div>
      <Card className='min-w-0'>
        <CardHeader>
          <CardTitle>客户端配置</CardTitle>
        </CardHeader>
        <CardContent className='space-y-4'>
          <Tabs
            value={client}
            onValueChange={(value) => setClient(value as typeof client)}
          >
            <TabsList>
              {clients.map((c) => (
                <TabsTrigger key={c} value={c}>
                  {c}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
          <p className='text-sm'>
            添加到 <code>{config.target}</code>
          </p>
          <pre className='bg-muted overflow-auto p-4 text-xs leading-6 break-all whitespace-pre-wrap'>
            {config.text}
          </pre>
          <div className='flex flex-wrap gap-2'>
            <Button size='sm' onClick={() => copy(config.text)}>
              <Copy />
              复制 {client} 配置
            </Button>
            <Button
              size='sm'
              variant='outline'
              onClick={() =>
                copy(
                  `设置 MMW_MCP_KEY，在 ${config.target} 添加以下配置。重启 ${client}，调用 mmw_context 检查权限。\n${config.text}`
                )
              }
            >
              复制接入说明
            </Button>
          </div>
          <div className='space-y-2 border-t pt-4 text-sm'>
            <strong>试试这样问 Agent</strong>
            <p className='text-muted-foreground'>
              帮我查一下 YouTube
              可能命中哪条分流规则，先预览改动和受影响的订阅。
            </p>
            <Button variant='link' className='px-0' onClick={debug}>
              打开调试预览 →
            </Button>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}

function Calls() {
  type Call = { id: number; path: string; status: number; at: string }
  const calls = useQuery({
    queryKey: ['mcp-calls'],
    gcTime: 0,
    queryFn: async () => (await api.get<Call[]>(path + '/calls')).data ?? [],
  })
  return (
    <Card>
      <CardHeader className='flex flex-row items-center justify-between'>
        <CardTitle>最近 100 次调用</CardTitle>
        <Button size='sm' variant='outline' onClick={() => calls.refetch()}>
          <RefreshCw />
          刷新
        </Button>
      </CardHeader>
      <CardContent className='divide-y text-sm'>
        {calls.isError && '读取调用记录失败'}
        {calls.data?.length === 0 && '暂无调用记录'}
        {calls.data?.map((c) => (
          <div
            key={c.id}
            className='flex flex-wrap items-center justify-between gap-2 py-3'
          >
            <div>
              <p className='break-all'>{c.path}</p>
              <small>{new Date(c.at).toLocaleString()}</small>
            </div>
            <Badge variant={c.status === 200 ? 'secondary' : 'destructive'}>
              {c.status === 200 ? '成功' : c.status === 403 ? '未授权' : '失败'}
            </Badge>
          </div>
        ))}
      </CardContent>
    </Card>
  )
}

export function MCPPanel() {
  const [tab, setTab] = useState(sections[0])
  const [selected, setSelected] = useState('')
  const [editor, setEditor] = useState<Editor>()
  const [changing, setChanging] = useState(false)
  const catalog = useQuery({
    queryKey: ['mcp-keys'],
    gcTime: 0,
    queryFn: async () => (await api.get<Catalog>(path + '/keys')).data,
  })
  const keys = catalog.data?.keys ?? []
  const valid = keys.filter(active)
  const current = selected ? valid.find((k) => k.id === selected) : valid[0]
  useEffect(() => {
    if (!current) return
    const timer = setInterval(() => {
      if (!active(current)) void catalog.refetch()
    }, 30000)
    return () => clearInterval(timer)
  }, [current, catalog.refetch])
  async function toggle(k: KeyInfo) {
    setChanging(true)
    try {
      await api.put(path + '/keys', { ...k, enabled: !k.enabled })
      await catalog.refetch()
      toast.success(k.enabled ? '密钥已停用' : '密钥已启用')
    } catch (error) {
      showError(error)
    } finally {
      setChanging(false)
    }
  }
  if (!catalog.data)
    return catalog.isError ? (
      <Button onClick={() => catalog.refetch()}>重新加载密钥</Button>
    ) : (
      <p>正在读取密钥…</p>
    )
  const { tools, scopes } = catalog.data
  return (
    <div className='min-w-0 space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-3'>
        {valid.length ? (
          <Select value={current?.id ?? ''} onValueChange={setSelected}>
            <SelectTrigger aria-label='调试密钥' className='max-w-full'>
              <SelectValue placeholder='选择调试密钥' />
            </SelectTrigger>
            <SelectContent>
              {valid.map((k) => (
                <SelectItem key={k.id} value={k.id}>
                  {k.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : (
          <p className='text-muted-foreground text-sm'>
            创建或启用密钥后即可接入和调试。
          </p>
        )}
        <Button onClick={() => setEditor({})}>
          <KeyRound />
          创建调用密钥
        </Button>
      </div>
      <Tabs value={tab} onValueChange={setTab} className='min-w-0 gap-4'>
        <TabsList className='h-auto w-full flex-wrap'>
          {sections.map((t) => (
            <TabsTrigger className='py-2' key={t} value={t}>
              {t}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value='MCP 接入'>
          <Setup
            key={current?.id + ':' + current?.scopes.join()}
            current={current}
            debug={() => setTab('调试预览')}
          />
        </TabsContent>
        <TabsContent value='调用密钥'>
          <Card>
            <CardHeader>
              <CardTitle>调用密钥</CardTitle>
            </CardHeader>
            <CardContent className='divide-y'>
              {!keys.length && <p className='text-sm'>还没有调用密钥。</p>}
              {keys.map((k) => (
                <div
                  key={k.id}
                  className='flex flex-wrap items-center justify-between gap-3 py-4'
                >
                  <div className='min-w-0 space-y-1'>
                    <strong className='break-all'>{k.name}</strong>{' '}
                    <Badge variant='secondary'>
                      {!k.enabled ? '已停用' : active(k) ? '已启用' : '已过期'}
                    </Badge>
                    <p className='text-muted-foreground text-xs'>
                      {k.scopes.map((s) => scopeLabels[s]).join(' · ')}
                    </p>
                    <p className='text-muted-foreground text-xs'>
                      到期时间 {new Date(k.expires).toLocaleString()}
                    </p>
                  </div>
                  <div className='flex flex-wrap gap-2'>
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => setEditor({ key: k })}
                    >
                      权限与有效期
                    </Button>
                    <Button
                      size='sm'
                      variant='outline'
                      disabled={changing}
                      onClick={() => toggle(k)}
                    >
                      {k.enabled ? '停用' : '启用'}
                    </Button>
                    <Button
                      size='sm'
                      variant='ghost'
                      className='text-destructive'
                      onClick={() => setEditor({ key: k, remove: true })}
                    >
                      撤销
                    </Button>
                  </div>
                </div>
              ))}
            </CardContent>
          </Card>
        </TabsContent>
        <TabsContent value='调试预览'>
          {current ? (
            <DebugPanel key={current.id} current={current} />
          ) : (
            <p>请先选择有效密钥。</p>
          )}
        </TabsContent>
        <TabsContent value='工具参考'>
          <Card>
            <CardHeader>
              <CardTitle>可用工具</CardTitle>
            </CardHeader>
            <CardContent className='divide-y text-sm'>
              {Object.entries(tools).map(([name, tool]) => (
                <div key={name} className='space-y-2 py-3'>
                  <div className='flex flex-wrap justify-between gap-2'>
                    <code>{name}</code>
                    <Badge variant='secondary'>
                      {current?.scopes.includes(tool.scope)
                        ? '已授权'
                        : scopeLabels[tool.scope]}
                    </Badge>
                  </div>
                  <p className='text-muted-foreground'>{tool.description}</p>
                </div>
              ))}
              <p className='pt-3'>
                修改前先读取版本并预览。每次写入使用新的
                request_id，重试同一次操作时复用。
              </p>
            </CardContent>
          </Card>
        </TabsContent>
        <TabsContent value='调用记录'>
          <Calls />
        </TabsContent>
      </Tabs>
      {editor && (
        <KeyDialog
          editor={editor}
          scopes={scopes}
          close={() => setEditor(undefined)}
          saved={(id) => {
            setSelected(editor.remove ? '' : id)
            void catalog.refetch()
          }}
        />
      )}
    </div>
  )
}
