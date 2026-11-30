import assert from 'node:assert/strict'
import { describe, it } from 'node:test'
import {
  filterMissingProxiesFromContent,
  filterMissingProxiesFromGroups,
  parseMissingProxyIssues,
  planMissingProxyFilter,
  type TemplateValidationIssue,
} from './template-v3-missing-proxies.ts'
import {
  PROXY_NODES_MARKER,
  REJECT_MARKER,
  createDefaultFormState,
  extractProxyGroups,
  parseTemplate,
  type ProxyGroupFormState,
} from './template-v3-utils.ts'

function missing(group: string, name: string): TemplateValidationIssue {
  return { group_name: group, reason: `代理组 "${group}" 引用了不存在的节点: "${name}"`, level: 'error' }
}

const template = `
port: 7890
proxy-provider-snapshots:
  - name: 良心云
    subscription_id: 1
    filter: ''
    exclude_filter: ''
    process_mode: client
proxy-groups:
  - name: 中转节点
    type: select
    use:
      - 良心云
    filter: HK
    exclude-filter: 千速喵
    proxies:
      - 良心云
      - 千速喵
      - 香港节点
      - DIRECT
  - name: JP AI 服务
    type: select
    proxies:
      - JP 日本节点
  - name: 香港节点
    type: select
    proxies:
      - 千速喵
      - 良心云
  - name: 兜底
    type: select
    include-all: true
    proxies:
      - 千速喵
rules:
  - MATCH,中转节点
`

function groupOf(content: string, name: string): Record<string, unknown> {
  const groups = parseTemplate(content)?.['proxy-groups'] as unknown as Array<Record<string, unknown>>
  const group = groups.find(item => item.name === name)
  assert.ok(group, `group ${name} should exist`)
  return group
}

describe('parseMissingProxyIssues', () => {
  it('只认「引用了不存在的节点」，其他错误忽略，并按组+名字去重', () => {
    const refs = parseMissingProxyIssues([
      missing('中转节点', '良心云'),
      missing('中转节点', '千速喵'),
      missing('中转节点', '良心云'),
      missing('JP AI 服务', 'JP 日本节点'),
      { group_name: '空组', reason: '代理组 "空组" 的proxies、use、filter和include-all字段都为空或不存在', level: 'error' },
      { group_name: '甲', reason: '代理组名称重复: "甲"', level: 'error' },
      { group_name: 'x' },
    ])
    assert.deepEqual(refs, [
      { group: '中转节点', name: '良心云' },
      { group: '中转节点', name: '千速喵' },
      { group: 'JP AI 服务', name: 'JP 日本节点' },
    ])
  })

  it('组名或节点名里带引号也能拆开', () => {
    const refs = parseMissingProxyIssues([missing('A "主" 组', '节点 "1"')])
    assert.deepEqual(refs, [{ group: 'A "主" 组', name: '节点 "1"' }])
  })

  it('没有 issues 时返回空', () => {
    assert.deepEqual(parseMissingProxyIssues(undefined), [])
    assert.deepEqual(parseMissingProxyIssues([]), [])
  })
})

describe('filterMissingProxiesFromContent', () => {
  const refs = parseMissingProxyIssues([
    missing('中转节点', '良心云'),
    missing('中转节点', '千速喵'),
    missing('JP AI 服务', 'JP 日本节点'),
  ])

  it('只从对应组的 proxies 删掉列出的名字', () => {
    const next = filterMissingProxiesFromContent(template, refs)
    assert.deepEqual(groupOf(next, '中转节点').proxies, ['香港节点', 'DIRECT'])
  })

  it('不删别的组里的同名项', () => {
    const next = filterMissingProxiesFromContent(template, refs)
    assert.deepEqual(groupOf(next, '香港节点').proxies, ['千速喵', '良心云'])
    assert.deepEqual(groupOf(next, '兜底').proxies, ['千速喵'])
  })

  it('不动 use、filter、exclude-filter 和代理集合副本', () => {
    const next = filterMissingProxiesFromContent(template, refs)
    const group = groupOf(next, '中转节点')
    assert.deepEqual(group.use, ['良心云'])
    assert.equal(group.filter, 'HK')
    assert.equal(group['exclude-filter'], '千速喵')
    assert.deepEqual(parseTemplate(next)?.['proxy-provider-snapshots'], parseTemplate(template)?.['proxy-provider-snapshots'])
    assert.equal(parseTemplate(next)?.port, 7890)
  })

  it('只删完全同名的项', () => {
    const content = `proxy-groups:\n  - name: G\n    type: select\n    proxies:\n      - 千速喵\n      - 千速喵2\n      - 千速\n      - " 千速喵"\n`
    const next = filterMissingProxiesFromContent(content, [{ group: 'G', name: '千速喵' }])
    assert.deepEqual(groupOf(next, 'G').proxies, ['千速喵2', '千速', ' 千速喵'])
  })

  it('删空的组不补 REJECT，proxies 保持为空', () => {
    const next = filterMissingProxiesFromContent(template, refs)
    const group = groupOf(next, 'JP AI 服务')
    assert.deepEqual(group.proxies, [])
    assert.ok(!JSON.stringify(group).includes(REJECT_MARKER))
  })

  it('组名不存在或名字不在该组 proxies 里时原样返回', () => {
    assert.equal(filterMissingProxiesFromContent(template, [{ group: '不存在', name: '千速喵' }]), template)
    assert.equal(filterMissingProxiesFromContent(template, [{ group: '中转节点', name: '别的名字' }]), template)
    assert.equal(filterMissingProxiesFromContent(template, []), template)
  })

  it('YAML 无法解析时原样返回', () => {
    const broken = 'proxy-groups: [\n  - : :'
    assert.equal(filterMissingProxiesFromContent(broken, refs), broken)
  })

  it('重名的组只处理第一个', () => {
    const content = `proxy-groups:\n  - name: G\n    type: select\n    proxies: [甲, 乙]\n  - name: G\n    type: select\n    proxies: [甲, 乙]\n`
    const next = filterMissingProxiesFromContent(content, [{ group: 'G', name: '甲' }])
    const groups = parseTemplate(next)?.['proxy-groups'] as unknown as Array<Record<string, unknown>>
    assert.deepEqual(groups[0].proxies, ['乙'])
    assert.deepEqual(groups[1].proxies, ['甲', '乙'])
  })
})

describe('planMissingProxyFilter', () => {
  it('按组列出将删除的名字，只列模板里真的有的', () => {
    const plan = planMissingProxyFilter(template, [
      ...parseMissingProxyIssues([
        missing('中转节点', '良心云'),
        missing('中转节点', '千速喵'),
        missing('JP AI 服务', 'JP 日本节点'),
      ]),
      { group: '中转节点', name: '模板里没有' },
      { group: '区域组里的组', name: '千速喵' },
    ])
    assert.deepEqual(plan.map(item => [item.group, item.names]), [
      ['中转节点', ['良心云', '千速喵']],
      ['JP AI 服务', ['JP 日本节点']],
    ])
  })

  it('删完后 proxies / use / filter / include-all 都没有才标记为空', () => {
    const plan = planMissingProxyFilter(template, [
      { group: '中转节点', name: '良心云' },
      { group: '中转节点', name: '千速喵' },
      { group: 'JP AI 服务', name: 'JP 日本节点' },
      { group: '香港节点', name: '千速喵' },
      { group: '香港节点', name: '良心云' },
      { group: '兜底', name: '千速喵' },
    ])
    const flags = Object.fromEntries(plan.map(item => [item.group, item.becomesEmpty]))
    assert.deepEqual(flags, {
      中转节点: false, // 还剩 proxies，另有 use / filter
      'JP AI 服务': true,
      香港节点: true,
      兜底: false, // include-all
    })
  })

  it('只剩 use 或 filter 时不算空', () => {
    const content = `proxy-groups:
  - name: A
    type: select
    use: [集合]
    proxies: [x]
  - name: B
    type: select
    filter: HK
    proxies: [x]
  - name: C
    type: select
    filter: "  "
    proxies: [x]
`
    const plan = planMissingProxyFilter(content, [
      { group: 'A', name: 'x' },
      { group: 'B', name: 'x' },
      { group: 'C', name: 'x' },
    ])
    assert.deepEqual(plan.map(item => item.becomesEmpty), [false, false, true])
  })
})

describe('filterMissingProxiesFromGroups', () => {
  function state(name: string, patch: Partial<ProxyGroupFormState>): ProxyGroupFormState {
    return { ...createDefaultFormState(name), ...patch }
  }

  it('从 staticProxies、proxyOrder、includedProxyGroups 删完全同名项，只动对应组', () => {
    const groups = [
      state('中转节点', {
        staticProxies: ['千速喵', '手填节点'],
        proxyOrder: [PROXY_NODES_MARKER, '千速喵', '香港节点'],
        includedProxyGroups: ['千速喵', '香港节点'],
      }),
      state('香港节点', {
        staticProxies: ['千速喵'],
        proxyOrder: ['千速喵'],
        includedProxyGroups: ['千速喵'],
      }),
    ]
    const next = filterMissingProxiesFromGroups(groups, [{ group: '中转节点', name: '千速喵' }])
    assert.deepEqual(next[0].staticProxies, ['手填节点'])
    assert.deepEqual(next[0].proxyOrder, [PROXY_NODES_MARKER, '香港节点'])
    assert.deepEqual(next[0].includedProxyGroups, ['香港节点'])
    assert.equal(next[1], groups[1])
    // 不修改传入的状态
    assert.deepEqual(groups[0].staticProxies, ['千速喵', '手填节点'])
  })

  it('不动 usedProviders，也不删与集合同名的顺序项', () => {
    const groups = [
      state('中转节点', {
        usedProviders: ['良心云'],
        staticProxies: ['良心云'],
        proxyOrder: ['良心云', PROXY_NODES_MARKER],
      }),
    ]
    const next = filterMissingProxiesFromGroups(groups, [{ group: '中转节点', name: '良心云' }])
    assert.deepEqual(next[0].usedProviders, ['良心云'])
    assert.deepEqual(next[0].staticProxies, [])
    assert.deepEqual(next[0].proxyOrder, ['良心云', PROXY_NODES_MARKER])
  })

  it('不动标记', () => {
    const groups = [state('G', { proxyOrder: [PROXY_NODES_MARKER, 'DIRECT', REJECT_MARKER], includeDefaultOutbound: true })]
    const next = filterMissingProxiesFromGroups(groups, [
      { group: 'G', name: PROXY_NODES_MARKER },
      { group: 'G', name: 'DIRECT' },
    ])
    assert.deepEqual(next[0].proxyOrder, [PROXY_NODES_MARKER, 'DIRECT', REJECT_MARKER])
  })

  it('与 YAML 过滤结果一致', () => {
    const refs = parseMissingProxyIssues([
      missing('中转节点', '良心云'),
      missing('中转节点', '千速喵'),
      missing('JP AI 服务', 'JP 日本节点'),
    ])
    const filteredYaml = filterMissingProxiesFromContent(template, refs)
    const fromYaml = extractProxyGroups(filteredYaml, {})
    const fromVisual = filterMissingProxiesFromGroups(extractProxyGroups(template, {}), refs)
    for (const name of ['中转节点', 'JP AI 服务', '香港节点', '兜底']) {
      const a = fromYaml.find(group => group.name === name)
      const b = fromVisual.find(group => group.name === name)
      assert.ok(a && b)
      assert.deepEqual(b.staticProxies, a.staticProxies, `${name} staticProxies`)
      // 与 use 同名的项在顺序里的位置可能不同（YAML 路径会把它挪到 use 的位置），内容一致即可。
      assert.deepEqual([...b.proxyOrder].sort(), [...a.proxyOrder].sort(), `${name} proxyOrder`)
      assert.deepEqual(b.includedProxyGroups, a.includedProxyGroups, `${name} includedProxyGroups`)
      assert.deepEqual(b.usedProviders, a.usedProviders, `${name} usedProviders`)
    }
  })
})
