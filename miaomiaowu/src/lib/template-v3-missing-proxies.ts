import {
  DIRECT_MARKER,
  PROXY_NODES_MARKER,
  PROXY_PROVIDERS_MARKER,
  REGION_PROXY_GROUPS_MARKER,
  REJECT_MARKER,
  parseTemplate,
  serializeTemplate,
  type ProxyGroupFormState,
} from './template-v3-utils.ts'

// 保存自检（/api/admin/template-v3/validate）返回的一条问题。
export interface TemplateValidationIssue {
  group_name?: string
  reason?: string
  level?: string
}

// 一条「代理组引用了不存在的节点」。
export interface MissingProxyRef {
  group: string
  name: string
}

// 确认框里按组展示的删除计划。
export interface MissingProxyFilterPlanItem {
  group: string
  names: string[]
  // 删完后这个组的 proxies / use / filter / include-all 全都没有。不会补 REJECT。
  becomesEmpty: boolean
}

// 后端校验文案：代理组 "<组名>" 引用了不存在的节点: "<节点名>"
// 组名和节点名都可能含引号，用固定的中间句做分隔，两端按贪婪匹配。
const MISSING_REF_PATTERN = /^代理组 "(.*)" 引用了不存在的节点: "(.*)"$/s

const NON_NODE_MARKERS = new Set([
  PROXY_NODES_MARKER,
  PROXY_PROVIDERS_MARKER,
  REGION_PROXY_GROUPS_MARKER,
  DIRECT_MARKER,
  REJECT_MARKER,
])

// 从校验 issues 里认出「引用了不存在的节点」。其他错误一律忽略。按出现顺序去重。
export function parseMissingProxyIssues(issues: TemplateValidationIssue[] | null | undefined): MissingProxyRef[] {
  const refs: MissingProxyRef[] = []
  const seen = new Set<string>()
  for (const issue of issues ?? []) {
    if (!issue || typeof issue.reason !== 'string') continue
    const match = MISSING_REF_PATTERN.exec(issue.reason)
    if (!match) continue
    const group = match[1].trim()
    const name = match[2]
    if (!group || !name) continue
    const key = `${group}\u0000${name}`
    if (seen.has(key)) continue
    seen.add(key)
    refs.push({ group, name })
  }
  return refs
}

type RawGroup = Record<string, unknown>

function groupNameOf(group: unknown): string {
  if (!group || typeof group !== 'object') return ''
  const name = (group as RawGroup).name
  return typeof name === 'string' ? name.trim() : ''
}

// 后端按名字取第一个代理组校验，重名的后续组不会被校验，这里同样只认第一个。
function firstGroupIndex(groups: unknown[], name: string): number {
  return groups.findIndex(group => groupNameOf(group) === name)
}

function namesByGroup(refs: MissingProxyRef[]): Map<string, string[]> {
  const result = new Map<string, string[]>()
  for (const ref of refs) {
    const names = result.get(ref.group) ?? []
    if (!names.includes(ref.name)) names.push(ref.name)
    result.set(ref.group, names)
  }
  return result
}

function isTruthyFlag(value: unknown): boolean {
  return value === true || (typeof value === 'string' && value !== '' && value !== 'false')
}

// 与下发时 patchEmptyProxyGroups 的空组判断一致。
function groupIsEmpty(group: RawGroup): boolean {
  if (Array.isArray(group.proxies) && group.proxies.length > 0) return false
  if (Array.isArray(group.use) && group.use.length > 0) return false
  if (typeof group.filter === 'string' && group.filter.trim() !== '') return false
  if (isTruthyFlag(group['include-all'])) return false
  if (isTruthyFlag(group['include-all-proxies'])) return false
  if (isTruthyFlag(group['include-all-providers'])) return false
  return true
}

function readProxyGroups(content: string): unknown[] | null {
  const template = parseTemplate(content)
  const groups = template?.['proxy-groups']
  return Array.isArray(groups) ? groups : null
}

// 只列出模板里真的写着的名字。名字不在对应组的 proxies 里（例如来自区域组生成），不列也不删。
export function planMissingProxyFilter(content: string, refs: MissingProxyRef[]): MissingProxyFilterPlanItem[] {
  const groups = readProxyGroups(content)
  if (!groups) return []

  const plan: MissingProxyFilterPlanItem[] = []
  for (const [groupName, names] of namesByGroup(refs)) {
    const index = firstGroupIndex(groups, groupName)
    if (index < 0) continue
    const group = groups[index] as RawGroup
    const proxies = group.proxies
    if (!Array.isArray(proxies)) continue

    const present = names.filter(name => !NON_NODE_MARKERS.has(name) && proxies.includes(name))
    if (present.length === 0) continue

    const remaining = { ...group, proxies: proxies.filter(item => !present.includes(item as string)) }
    plan.push({ group: groupName, names: present, becomesEmpty: groupIsEmpty(remaining) })
  }
  return plan
}

// 只从对应代理组的 proxies 里删掉同名项。use / filter / exclude-filter / 代理集合副本都不动，
// 也不补 REJECT。没有可删的项时原样返回，不重新序列化。
export function filterMissingProxiesFromContent(content: string, refs: MissingProxyRef[]): string {
  const plan = planMissingProxyFilter(content, refs)
  if (plan.length === 0) return content

  const template = parseTemplate(content)
  const groups = template?.['proxy-groups']
  if (!template || !Array.isArray(groups)) return content

  for (const item of plan) {
    const group = groups[firstGroupIndex(groups, item.group)] as unknown as RawGroup
    group.proxies = (group.proxies as unknown[]).filter(entry => !item.names.includes(entry as string))
  }
  return serializeTemplate(template)
}

// 可视化状态里同步删掉同名项：staticProxies、proxyOrder、includedProxyGroups。
// 不动 usedProviders，也不动各类标记。
export function filterMissingProxiesFromGroups(
  groups: ProxyGroupFormState[],
  refs: MissingProxyRef[],
): ProxyGroupFormState[] {
  const byGroup = namesByGroup(refs)
  const firstIndexByName = new Map<string, number>()
  groups.forEach((group, index) => {
    const name = group.name.trim()
    if (!firstIndexByName.has(name)) firstIndexByName.set(name, index)
  })

  return groups.map((group, index) => {
    const names = byGroup.get(group.name.trim())
    if (!names || firstIndexByName.get(group.name.trim()) !== index) return group

    const removable = new Set(names.filter(name => !NON_NODE_MARKERS.has(name)))
    if (removable.size === 0) return group

    const usedProviders = new Set(group.usedProviders ?? [])
    return {
      ...group,
      staticProxies: group.staticProxies.filter(item => !removable.has(item)),
      proxyOrder: group.proxyOrder.filter(item => !removable.has(item) || usedProviders.has(item)),
      includedProxyGroups: group.includedProxyGroups.filter(item => !removable.has(item)),
    }
  })
}
