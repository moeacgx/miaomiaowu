import { isAxiosError } from 'axios'
import { toast } from 'sonner'
import { api } from '@/lib/api'

export const path = '/api/admin/mcp'
export const scopeLabels = {
  read: '读取与预览',
  template: '修改模板',
  rule: '修改自定义规则',
  collection: '修改代理集合',
  subscription_override: '修改订阅覆写',
  refresh: '刷新关联订阅',
}
export type Scope = keyof typeof scopeLabels
export type KeyInfo = {
  id: string
  name: string
  enabled: boolean
  expires: string
  scopes: Scope[]
}
export type Catalog = {
  keys: KeyInfo[]
  tools: Record<string, { description: string; scope: Scope }>
  scopes: Scope[]
}
export function active(key: KeyInfo) {
  return key.enabled && Date.parse(key.expires) > Date.now()
}
export function showError(error: unknown) {
  const reason = isAxiosError(error) && error.response?.data?.error
  toast.error(
    typeof reason === 'string' ? reason : '请求失败，请检查连接后重试'
  )
}
export async function run<T>(id: string, tool: string, args: object = {}) {
  const result = await api.post<T>(`${path}/run`, { id, tool, args })
  return result.data
}
export async function refreshSubscription(
  keyId: string,
  id: number,
  request: string
) {
  await run(keyId, 'mmw_subscription_refresh', {
    id,
    request_id: request + '-' + id,
  })
  toast.success('已重新生成订阅，请在客户端更新')
}
export async function copy(value: string) {
  try {
    await navigator.clipboard.writeText(value)
    toast.success('已复制')
  } catch {
    toast.error('浏览器无法访问剪贴板，请选中文字手动复制')
  }
}
export function requestID() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (n) =>
    n.toString(16).padStart(2, '0')
  ).join('')
}
