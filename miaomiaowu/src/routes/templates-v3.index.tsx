// @ts-nocheck
import { useState, useEffect, useCallback, useRef } from 'react'
import { createFileRoute, redirect } from '@tanstack/react-router'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { Plus, Pencil, Trash2, Eye, Upload, Save, X, Star, Globe2, RefreshCw } from 'lucide-react'

import { useAuthStore } from '@/stores/auth-store'
import { api } from '@/lib/api'
import { useMediaQuery } from '@/hooks/use-media-query'
import { cn } from '@/lib/utils'

const TEMPLATE_DRAFT_KEY_PREFIX = 'mmw_template_v3_draft_'

import { DataTable } from '@/components/data-table'
import type { DataTableColumn } from '@/components/data-table'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogFooter } from '@/components/ui/dialog'
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'
import { Badge } from '@/components/ui/badge'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'

import { ProxyGroupEditor } from '@/components/template-v3/proxy-group-editor'
import { TemplatePreview } from '@/components/template-v3/template-preview'
import { TemplateUploadDialog } from '@/components/template-v3/template-upload-dialog'
import { TemplateSourceUpdateDialog } from '@/components/template-v3/template-source-update-dialog'
import { Switch } from '@/components/ui/switch'
import { Label } from '@/components/ui/label'
import {
  appendCollectionsToProxyGroup,
  conflictingNewProxyGroupNames,
  extractProxyGroups,
  extractProxyProviderSnapshots,
  extractTemplateVariables,
  planNewProxyGroupsFromCollections,
  resolveNewProxyGroupName,
  snapshotsAfterGroupDelete,
  snapshotsForSelectedCollections,
  updateProxyGroups,
  updateProxyProviderSnapshots,
  createDefaultFormState,
  parseTemplate,
  generateProxyGroupsPreview,
  generateRegionProxyGroups,
  getRegionProxyGroupNames,
  PROXY_NODES_MARKER,
  PROXY_PROVIDERS_MARKER,
  REGION_PROXY_GROUPS_MARKER,
  PROXY_NODES_DISPLAY,
  PROXY_PROVIDERS_DISPLAY,
  REGION_PROXY_GROUPS_DISPLAY,
  type ProxyGroupFormState,
  type ProxyProviderSnapshot,
} from '@/lib/template-v3-utils'
import {
  filterMissingProxiesFromContent,
  filterMissingProxiesFromGroups,
  parseMissingProxyIssues,
  planMissingProxyFilter,
  type MissingProxyFilterPlanItem,
  type MissingProxyRef,
} from '@/lib/template-v3-missing-proxies'

interface MissingProxyPrompt {
  content: string
  validation: any
  refs: MissingProxyRef[]
  plan: MissingProxyFilterPlanItem[]
}

export const Route = createFileRoute('/templates-v3/')({
  beforeLoad: () => {
    const token = useAuthStore.getState().auth.accessToken
    if (!token) {
      throw redirect({ to: '/' })
    }
  },
  component: TemplatesV3Page,
})

function TemplatesV3Page() {
  const queryClient = useQueryClient()
  const isMobile = useMediaQuery('(max-width: 767px)')
  const isTablet = useMediaQuery('(min-width: 768px) and (max-width: 1024px)')
  const isDesktop = useMediaQuery('(min-width: 1025px)')

  // Dialog states
  const [isEditorOpen, setIsEditorOpen] = useState(false)
  const [isUploadDialogOpen, setIsUploadDialogOpen] = useState(false)
  const [isDeleteDialogOpen, setIsDeleteDialogOpen] = useState(false)
  const [isRenameDialogOpen, setIsRenameDialogOpen] = useState(false)
  const [isCloseConfirmOpen, setIsCloseConfirmOpen] = useState(false)
  const [isDraftRecoveryOpen, setIsDraftRecoveryOpen] = useState(false)
  // 保存自检发现模板里写着不存在的节点时，等用户确认是否过滤。ref 让确认和关闭两条路径只处理一次。
  const [missingProxyPrompt, setMissingProxyPrompt] = useState<MissingProxyPrompt | null>(null)
  const missingProxyPromptRef = useRef<MissingProxyPrompt | null>(null)

  // Editing state
  const [editingTemplateName, setEditingTemplateName] = useState<string | null>(null)
	const isSurgeTemplate = editingTemplateName?.toLowerCase().endsWith('.conf') ?? false
	const isLoonTemplate = editingTemplateName?.toLowerCase().endsWith('.lcf') ?? false
	const isQXTemplate = editingTemplateName?.toLowerCase().endsWith('.qx') ?? false
	const isSingboxTemplate = editingTemplateName?.toLowerCase().endsWith('.json') ?? false
	// Surge / Loon / QX 模板都是纯文本段落式配置,sing-box 模板是 JSON:只走文本编辑,不进可视化解析。
	const isTextTemplate = isSurgeTemplate || isLoonTemplate || isQXTemplate || isSingboxTemplate
	const textTemplateLabel = isSurgeTemplate ? 'Surge' : isLoonTemplate ? 'Loon' : isQXTemplate ? 'Quantumult X' : isSingboxTemplate ? 'sing-box' : ''
  const [templateContent, setTemplateContent] = useState('')
  const [proxyGroups, setProxyGroups] = useState<ProxyGroupFormState[]>([])
  const [editorTab, setEditorTab] = useState<'visual' | 'yaml'>('visual')
  const [isDirty, setIsDirty] = useState(false)
  const isInitLoadRef = useRef(false)
  const pendingDraftRef = useRef<any>(null)
  const [enableRegionProxyGroups, setEnableRegionProxyGroups] = useState(false)
  const [templateVariables, setTemplateVariables] = useState<Record<string, string>>({})
  const [providerSnapshots, setProviderSnapshots] = useState<ProxyProviderSnapshot[]>([])

  // Delete/Rename state
  const [deletingTemplateName, setDeletingTemplateName] = useState<string | null>(null)
  const [renamingTemplate, setRenamingTemplate] = useState<string | null>(null)
  const [newTemplateName, setNewTemplateName] = useState('')

  // Preview state
  const [previewContent, setPreviewContent] = useState('')
  const [isPreviewLoading, setIsPreviewLoading] = useState(false)
  const [isPreviewOpen, setIsPreviewOpen] = useState(false)

  // List preview state (for eye button in table)
  const [listPreviewOpen, setListPreviewOpen] = useState(false)
  const [listPreviewContent, setListPreviewContent] = useState('')
  const [listPreviewLoading, setListPreviewLoading] = useState(false)
  const [listPreviewTemplateName, setListPreviewTemplateName] = useState<string | null>(null)
  const [listPreviewTemplateContent, setListPreviewTemplateContent] = useState('')

  // Proxy collection selector state
  const [isProxyCollectionSelectorOpen, setIsProxyCollectionSelectorOpen] = useState(false)
  const [selectedProxyCollections, setSelectedProxyCollections] = useState<string[]>([])
  const [targetProxyGroupIndex, setTargetProxyGroupIndex] = useState<number>(0)
  const [createNewGroupMode, setCreateNewGroupMode] = useState(false)
  const [groupNameEdits, setGroupNameEdits] = useState<Record<string, string>>({})

  // Fetch templates list
  const { data: templateListData, isLoading } = useQuery<{ templates: string[]; visibility: Record<string, boolean>; sources?: Record<string, string> }>({
    queryKey: ['rule-templates'],
    queryFn: async () => {
      const response = await api.get('/api/admin/rule-templates')
	  return response.data
	},
  })
	const templates = templateListData?.templates ?? []
	const visibility = templateListData?.visibility ?? {}
	// 从链接导入的模板记着来源链接,「从链接更新」时直接用
	const templateSources: Record<string, string> = templateListData?.sources ?? {}
	const [sourceUpdating, setSourceUpdating] = useState<string | null>(null)
	const { data: defaultTemplates } = useQuery({ queryKey: ['user-default-template'], queryFn: async () => (await api.get('/api/user/default-template')).data })
	const { data: profile } = useQuery({ queryKey: ['user-profile'], queryFn: async () => (await api.get('/api/user/profile')).data })
	const defaultMutation = useMutation({
	  mutationFn: async (name: string) => {
		const lower = name.toLowerCase()
		const isConf = lower.endsWith('.conf')
		const isLcf = lower.endsWith('.lcf')
		const isQx = lower.endsWith('.qx')
		const isJson = lower.endsWith('.json')
		return api.put('/api/user/default-template', {
		  default_template_filename: isConf || isLcf || isQx || isJson ? (defaultTemplates?.default_template_filename ?? '') : name,
		  default_surge_template_filename: isConf ? name : (defaultTemplates?.default_surge_template_filename ?? ''),
		  default_loon_template_filename: isLcf ? name : (defaultTemplates?.default_loon_template_filename ?? ''),
		  default_qx_template_filename: isQx ? name : (defaultTemplates?.default_qx_template_filename ?? ''),
		  default_singbox_template_filename: isJson ? name : (defaultTemplates?.default_singbox_template_filename ?? ''),
		})
	  },
	  onSuccess: () => { queryClient.invalidateQueries({ queryKey: ['user-default-template'] }); toast.success('默认模板已更新') },
	  onError: (error: any) => toast.error(error.response?.data?.error || '设置默认模板失败'),
	})
	const visibilityMutation = useMutation({
	  mutationFn: async (name: string) => api.put('/api/admin/rule-templates/visibility', { filename: name, public: !visibility[name] }),
	  onSuccess: () => { queryClient.invalidateQueries({ queryKey: ['rule-templates'] }); toast.success('模板可见性已更新') },
	  onError: (error: any) => toast.error(error.response?.data || '更新可见性失败'),
	})

  // Fetch template content when editing
  const { data: templateData } = useQuery({
    queryKey: ['rule-template', editingTemplateName],
    queryFn: async () => {
      const response = await api.get(`/api/admin/rule-templates/${encodeURIComponent(editingTemplateName!)}`)
      return response.data.content as string
    },
    enabled: !!editingTemplateName && isEditorOpen,
  })

  // Fetch nodes for preview
  const { data: nodesData } = useQuery({
    queryKey: ['nodes-for-preview'],
    queryFn: async () => {
      const response = await api.get('/api/admin/nodes')
      const nodes = response.data.nodes || []
      // Convert nodes to Clash format by parsing clash_config
      return nodes.map((node: any) => {
        if (node.clash_config) {
          try {
            return JSON.parse(node.clash_config)
          } catch {
            return { name: node.node_name, type: node.protocol }
          }
        }
        return { name: node.node_name, type: node.protocol }
      }).filter((n: any) => n.name && n.type)
    },
    enabled: isEditorOpen,
  })

  const { data: proxyProviderConfigsData } = useQuery({
    queryKey: ['proxy-provider-configs'],
    queryFn: async () => {
      const response = await api.get('/api/user/proxy-provider-configs')
      return response.data as Array<{
        id: number
        name: string
        external_subscription_id: number
        filter?: string
        exclude_filter?: string
        process_mode?: string
      }>
    },
    enabled: isEditorOpen && !isTextTemplate,
  })
  const proxyProviderConfigs = proxyProviderConfigsData ?? []

  const { data: externalSubsData } = useQuery({
    queryKey: ['external-subscriptions'],
    queryFn: async () => {
      const response = await api.get('/api/user/external-subscriptions')
      return response.data as Array<{ id: number; name: string }>
    },
    enabled: isEditorOpen && !isTextTemplate,
  })
  const externalSubs = externalSubsData ?? []
  const collectionSources = proxyProviderConfigs.map((config) => ({
    name: config.name,
    subscriptionId: config.external_subscription_id || 0,
    filter: config.filter || '',
    excludeFilter: config.exclude_filter || '',
    processMode: config.process_mode || '',
  }))
  const newGroupNameConflicts = conflictingNewProxyGroupNames(
    selectedProxyCollections,
    groupNameEdits,
    proxyGroups.map((group) => group.name),
  )

  // Update template mutation
  const updateMutation = useMutation({
    mutationFn: async ({ name, content }: { name: string; content: string }) => {
      await api.put(`/api/admin/rule-templates/${encodeURIComponent(name)}`, { content })
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['rule-templates'] })
      queryClient.invalidateQueries({ queryKey: ['rule-template', editingTemplateName] })
      if (editingTemplateName) {
        localStorage.removeItem(TEMPLATE_DRAFT_KEY_PREFIX + editingTemplateName)
      }
      toast.success('模板保存成功')
      setIsDirty(false)
      // Close editor after successful save
      setIsEditorOpen(false)
      setEditingTemplateName(null)
      setTemplateContent('')
      setProxyGroups([])
    },
    onError: (error: any) => {
      toast.error(error.response?.data?.error || '保存失败')
    },
  })

  // Delete template mutation
  const deleteMutation = useMutation({
    mutationFn: async (name: string) => {
      await api.delete(`/api/admin/rule-templates/${encodeURIComponent(name)}`)
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['rule-templates'] })
      toast.success('模板已删除')
      setIsDeleteDialogOpen(false)
      setDeletingTemplateName(null)
    },
    onError: (error: any) => {
      toast.error(error.response?.data?.error || '删除失败')
    },
  })

  // Upload template mutation
  const uploadMutation = useMutation({
    mutationFn: async (file: File) => {
      const formData = new FormData()
      formData.append('template', file)
      await api.post('/api/admin/rule-templates/upload', formData, {
        headers: { 'Content-Type': 'multipart/form-data' },
      })
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['rule-templates'] })
      toast.success('模板上传成功')
      setIsUploadDialogOpen(false)
    },
    onError: (error: any) => {
      toast.error(error.response?.data?.error || '上传失败')
    },
  })

  // Create template mutation (for paste/blank)
  const createMutation = useMutation({
    mutationFn: async ({ name, content, sourceUrl }: { name: string; content: string; sourceUrl?: string }) => {
      const formData = new FormData()
      const blob = new Blob([content], { type: 'text/yaml' })
      formData.append('template', blob, name)
      if (sourceUrl) formData.append('source_url', sourceUrl)
      await api.post('/api/admin/rule-templates/upload', formData, {
        headers: { 'Content-Type': 'multipart/form-data' },
      })
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['rule-templates'] })
      toast.success('模板创建成功')
      setIsUploadDialogOpen(false)
    },
    onError: (error: any) => {
      toast.error(error.response?.data?.error || '创建失败')
    },
  })

  // Rename template mutation
  const renameMutation = useMutation({
    mutationFn: async ({ oldName, newName }: { oldName: string; newName: string }) => {
      await api.post('/api/admin/rule-templates/rename', { old_name: oldName, new_name: newName })
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['rule-templates'] })
      toast.success('模板重命名成功')
      setIsRenameDialogOpen(false)
      setRenamingTemplate(null)
      setNewTemplateName('')
    },
    onError: (error: any) => {
      toast.error(error.response?.data?.error || '重命名失败')
    },
  })

  // Load template content when data is fetched
  useEffect(() => {
    if (templateData && isEditorOpen) {
      isInitLoadRef.current = true
      setTemplateContent(templateData)
	  if (isTextTemplate) {
		setEditorTab('yaml')
		setTemplateVariables({})
		setProxyGroups([])
		setEnableRegionProxyGroups(false)
		setProviderSnapshots([])
		setIsDirty(false)
		isInitLoadRef.current = false
		return
	  }
      const vars = extractTemplateVariables(templateData)
      setTemplateVariables(vars)
      const groups = extractProxyGroups(templateData, vars)
      setProxyGroups(groups)
      setProviderSnapshots(extractProxyProviderSnapshots(templateData))
      // Auto-enable region proxy groups toggle if any group has includeRegionProxyGroups
      const hasRegionProxyGroups = groups.some(g => g.includeRegionProxyGroups)
      setEnableRegionProxyGroups(hasRegionProxyGroups)
      setIsDirty(false)
      // Allow ProxyGroupSelect's ensureMarkers setTimeout to finish before enabling dirty tracking
      setTimeout(() => {
        isInitLoadRef.current = false
        // Check for local draft
        if (editingTemplateName) {
          const draftJson = localStorage.getItem(TEMPLATE_DRAFT_KEY_PREFIX + editingTemplateName)
          if (draftJson) {
            try {
              const draft = JSON.parse(draftJson)
              // Normalize templateData the same way draft was saved
              const vars = extractTemplateVariables(templateData)
              const groups = extractProxyGroups(templateData, vars)
              const withGroups = groups.length > 0 ? updateProxyGroups(templateData, groups) : templateData
              const normalizedData = updateProxyProviderSnapshots(withGroups, extractProxyProviderSnapshots(templateData))
              if (draft.templateContent !== normalizedData) {
                pendingDraftRef.current = draft
                setIsDraftRecoveryOpen(true)
              } else {
                localStorage.removeItem(TEMPLATE_DRAFT_KEY_PREFIX + editingTemplateName)
              }
            } catch {
              localStorage.removeItem(TEMPLATE_DRAFT_KEY_PREFIX + editingTemplateName)
            }
          }
        }
      }, 50)
    }
  }, [templateData, isEditorOpen, isTextTemplate])

  // Auto-refresh proxy-groups preview when proxyGroups changes
  useEffect(() => {
    if (!isEditorOpen) return

    // Generate proxy-groups YAML preview locally (no API call needed)
    if (proxyGroups.length > 0) {
      const preview = generateProxyGroupsPreview(proxyGroups)
      setPreviewContent(preview)
    } else {
      setPreviewContent('')
    }
  }, [proxyGroups, isEditorOpen])

  // Write draft to localStorage when dirty
  useEffect(() => {
    if (!isDirty || !editingTemplateName || isInitLoadRef.current) return
    let content = templateContent
    if (editorTab === 'visual') {
      if (proxyGroups.length > 0) content = updateProxyGroups(content, proxyGroups)
      content = updateProxyProviderSnapshots(content, providerSnapshots)
    }
    const draft = {
      templateContent: content,
      proxyGroups,
      enableRegionProxyGroups,
      templateVariables,
      editorTab,
      savedAt: Date.now(),
    }
    localStorage.setItem(TEMPLATE_DRAFT_KEY_PREFIX + editingTemplateName, JSON.stringify(draft))
  }, [isDirty, templateContent, proxyGroups, providerSnapshots, enableRegionProxyGroups, templateVariables, editorTab, editingTemplateName])

  const applyVisualToContent = useCallback((content: string) => {
    let next = content
    if (proxyGroups.length > 0) next = updateProxyGroups(next, proxyGroups)
    return updateProxyProviderSnapshots(next, providerSnapshots)
  }, [proxyGroups, providerSnapshots])

  // Sync proxy groups to YAML when switching tabs
  const syncProxyGroupsToYaml = useCallback(() => {
    setTemplateContent(applyVisualToContent(templateContent))
  }, [applyVisualToContent, templateContent])

  // Handle tab change
  const handleTabChange = (tab: string) => {
    if (editorTab === 'visual' && tab === 'yaml') {
      syncProxyGroupsToYaml()
    } else if (editorTab === 'yaml' && tab === 'visual') {
      const vars = extractTemplateVariables(templateContent)
      setTemplateVariables(vars)
      setProxyGroups(extractProxyGroups(templateContent, vars))
      setProviderSnapshots(extractProxyProviderSnapshots(templateContent))
    }
    setEditorTab(tab as 'visual' | 'yaml')
  }

  // Handle edit
  const handleEdit = (name: string) => {
    setEditingTemplateName(name)
    setIsEditorOpen(true)
    setEditorTab('visual')
    setPreviewContent('')
  }

  // Handle delete
  const handleDelete = (name: string) => {
    setDeletingTemplateName(name)
    setIsDeleteDialogOpen(true)
  }

  // Handle rename
  const handleRename = (name: string) => {
    setRenamingTemplate(name)
    setNewTemplateName(name)
    setIsRenameDialogOpen(true)
  }

  // Handle list preview (eye button in table)
  const handleListPreview = async (name: string) => {
    setListPreviewTemplateName(name)
    setListPreviewOpen(true)
    setListPreviewLoading(true)
    setListPreviewContent('')
    setListPreviewTemplateContent('')

    try {
      // Fetch template content
      const templateResponse = await api.get(`/api/admin/rule-templates/${encodeURIComponent(name)}`)
      const content = templateResponse.data.content
      setListPreviewTemplateContent(content)

      // Fetch nodes for preview
      const nodesResponse = await api.get('/api/admin/nodes')
      const nodes = (nodesResponse.data.nodes || []).map((node: any) => {
        if (node.clash_config) {
          try {
            return JSON.parse(node.clash_config)
          } catch {
            return { name: node.node_name, type: node.protocol }
          }
        }
        return { name: node.node_name, type: node.protocol }
      }).filter((n: any) => n.name && n.type)

      // Generate preview
      const previewResponse = await api.post('/api/admin/template-v3/preview', {
        template_content: content,
        proxies: nodes,
      })
      setListPreviewContent(previewResponse.data.content)
    } catch (error: any) {
      toast.error(error.response?.data?.error || '预览生成失败')
      setListPreviewOpen(false)
    } finally {
      setListPreviewLoading(false)
    }
  }

  // 保存内容并关闭或保留编辑器，沿用原有的校验结果提示
  const persistTemplateContent = async (content: string) => {
    if (!editingTemplateName) return
    await api.put(`/api/admin/rule-templates/${encodeURIComponent(editingTemplateName)}`, { content })
    queryClient.invalidateQueries({ queryKey: ['rule-templates'] })
    queryClient.invalidateQueries({ queryKey: ['rule-template', editingTemplateName] })
    localStorage.removeItem(TEMPLATE_DRAFT_KEY_PREFIX + editingTemplateName)
    setIsDirty(false)
  }

  const reportValidation = (validation: any) => {
    if (validation.valid) {
      // No issues found
      toast.success(validation.message || '模板保存成功')
      // Close editor after successful save with no issues
      setIsEditorOpen(false)
      setEditingTemplateName(null)
      setTemplateContent('')
      setProxyGroups([])
    } else {
      // Issues found - show them but keep editor open
      const issueList = validation.issues.map((issue: any) =>
        `代理组「${issue.group_name}」: ${issue.reason}`
      ).join('\n')

      toast.error(
        <div className="space-y-1">
          <div className="font-semibold">{validation.message}</div>
          <div className="text-xs whitespace-pre-wrap">{issueList}</div>
        </div>,
        { duration: 10000 }
      )
      // Keep editor open so user can fix issues
    }
  }

  const handleSaveError = (error: any, content: string) => {
    if (!editingTemplateName) return
    // Validation API failed - still try to save
    if (error.response?.status === 404 || error.response?.status === 405) {
      // Validation endpoint not available, save directly (old behavior)
      updateMutation.mutate({ name: editingTemplateName, content })
    } else {
      toast.error(error.response?.data?.error || '保存失败')
    }
  }

  const validateTemplate = async (content: string) => {
    const response = await api.post('/api/admin/template-v3/validate', {
      template_content: content,
      template_name: editingTemplateName,
    })
    return response.data
  }

  // Handle save
  const handleSave = async () => {
    if (!editingTemplateName || missingProxyPromptRef.current) return
    let content = templateContent
    if (editorTab === 'visual') {
      content = applyVisualToContent(templateContent)
    }

    // 1. First, validate the template
    try {
      const validation = await validateTemplate(content)

      // 发现模板 proxies 里写着不存在的节点：先不保存，问用户是否过滤
      if (!validation.valid) {
        const refs = parseMissingProxyIssues(validation.issues)
        const plan = planMissingProxyFilter(content, refs)
        if (plan.length > 0) {
          const prompt = { content, validation, refs, plan }
          missingProxyPromptRef.current = prompt
          setMissingProxyPrompt(prompt)
          return
        }
      }

      // 2. Always save the template content (even if validation fails)
      await persistTemplateContent(content)

      // 3. Show validation results
      reportValidation(validation)
    } catch (error: any) {
      handleSaveError(error, content)
    }
  }

  // 「过滤并保存」：只从对应代理组的 proxies 删掉缺的节点，YAML 与可视化状态同步，保存后再校验一次
  const handleConfirmFilterMissing = async () => {
    const prompt = missingProxyPromptRef.current
    if (!prompt) return
    missingProxyPromptRef.current = null
    setMissingProxyPrompt(null)

    const filtered = filterMissingProxiesFromContent(prompt.content, prompt.refs)
    setTemplateContent(filtered)
    setProxyGroups(groups => filterMissingProxiesFromGroups(groups, prompt.refs))

    try {
      await persistTemplateContent(filtered)
      reportValidation(await validateTemplate(filtered))
    } catch (error: any) {
      handleSaveError(error, filtered)
    }
  }

  // 「先不改」、点遮罩、按 Esc：保存原文，再提示原来的错误列表
  const handleDeclineFilterMissing = async () => {
    const prompt = missingProxyPromptRef.current
    if (!prompt) return
    missingProxyPromptRef.current = null
    setMissingProxyPrompt(null)

    try {
      await persistTemplateContent(prompt.content)
      reportValidation(prompt.validation)
    } catch (error: any) {
      handleSaveError(error, prompt.content)
    }
  }

  // Handle close editor
  const handleCloseEditor = () => {
    if (isDirty) {
      setIsCloseConfirmOpen(true)
      return
    }
    doCloseEditor()
  }

  const doCloseEditor = () => {
    setIsEditorOpen(false)
    setEditingTemplateName(null)
    setTemplateContent('')
    setProxyGroups([])
    setPreviewContent('')
    setIsDirty(false)
    setIsCloseConfirmOpen(false)
    setEnableRegionProxyGroups(false)
    setProviderSnapshots([])
  }

  const handleRecoverDraft = () => {
    const draft = pendingDraftRef.current
    if (!draft) return
    isInitLoadRef.current = true
    setTemplateContent(draft.templateContent)
    setProxyGroups(draft.proxyGroups)
    setProviderSnapshots(extractProxyProviderSnapshots(draft.templateContent || ''))
    setEnableRegionProxyGroups(draft.enableRegionProxyGroups)
    setTemplateVariables(draft.templateVariables)
    setEditorTab(draft.editorTab)
    setIsDirty(true)
    setTimeout(() => { isInitLoadRef.current = false }, 50)
    setIsDraftRecoveryOpen(false)
    pendingDraftRef.current = null
  }

  const handleDiscardDraft = () => {
    if (editingTemplateName) {
      localStorage.removeItem(TEMPLATE_DRAFT_KEY_PREFIX + editingTemplateName)
    }
    setIsDraftRecoveryOpen(false)
    pendingDraftRef.current = null
  }

  // Region proxy group names for checking
  const regionGroupNames = getRegionProxyGroupNames()

  // Handle region proxy groups toggle
  const handleRegionProxyGroupsToggle = (enabled: boolean) => {
    setEnableRegionProxyGroups(enabled)
    setIsDirty(true)

    if (enabled) {
      // Add region proxy groups at the end
      const regionGroups = generateRegionProxyGroups('url-test')
      // Filter out any existing region groups to avoid duplicates
      const nonRegionGroups = proxyGroups.filter(g => !regionGroupNames.includes(g.name))
      setProxyGroups([...nonRegionGroups, ...regionGroups])
    } else {
      // Remove region proxy groups and clear includeRegionProxyGroups from all groups
      const updatedGroups = proxyGroups
        .filter(g => !regionGroupNames.includes(g.name))
        .map(g => ({
          ...g,
          includeRegionProxyGroups: false,
          // Remove REGION_PROXY_GROUPS_MARKER from proxyOrder
          proxyOrder: g.proxyOrder.filter(item => item !== REGION_PROXY_GROUPS_MARKER),
        }))
      setProxyGroups(updatedGroups)
    }
  }

  // Handle proxy group change
  const handleProxyGroupChange = (index: number, group: ProxyGroupFormState) => {
    const newGroups = [...proxyGroups]
    newGroups[index] = group
    setProxyGroups(newGroups)
    if (!isInitLoadRef.current) {
      setIsDirty(true)
    }
  }

  // Handle proxy group delete
  const handleProxyGroupDelete = (index: number) => {
    const deleted = proxyGroups[index]
    const remaining = proxyGroups.filter((_, i) => i !== index)
    setProxyGroups(remaining)
    if (deleted) {
      const nextSnapshots = snapshotsAfterGroupDelete(providerSnapshots, deleted.name, remaining)
      if (nextSnapshots.length !== providerSnapshots.length) {
        setProviderSnapshots(nextSnapshots)
      }
    }
    setIsDirty(true)
  }

  // Handle proxy group move
  const handleProxyGroupMoveUp = (index: number) => {
    if (index === 0) return
    const newGroups = [...proxyGroups]
    ;[newGroups[index - 1], newGroups[index]] = [newGroups[index], newGroups[index - 1]]
    setProxyGroups(newGroups)
    setIsDirty(true)
  }

  const handleProxyGroupMoveDown = (index: number) => {
    if (index === proxyGroups.length - 1) return
    const newGroups = [...proxyGroups]
    ;[newGroups[index], newGroups[index + 1]] = [newGroups[index + 1], newGroups[index]]
    setProxyGroups(newGroups)
    setIsDirty(true)
  }

  // Handle add proxy group
  const subscriptionName = (id: number) => externalSubs.find(sub => sub.id === id)?.name || (id ? `订阅 #${id}` : '未关联订阅')

  const toggleProviderSnapshot = (config: { name: string; external_subscription_id: number; filter?: string; exclude_filter?: string; process_mode?: string }) => {
    const exists = providerSnapshots.some(snapshot => snapshot.name === config.name)
    if (exists) {
      setProviderSnapshots(providerSnapshots.filter(snapshot => snapshot.name !== config.name))
      setProxyGroups(proxyGroups.map(group => ({
        ...group,
        usedProviders: (group.usedProviders || []).filter(name => name !== config.name),
        proxyOrder: group.proxyOrder.filter(name => name !== config.name),
      })))
    } else {
      setProviderSnapshots([...providerSnapshots, {
        name: config.name,
        subscriptionId: config.external_subscription_id || 0,
        filter: config.filter || '',
        excludeFilter: config.exclude_filter || '',
        processMode: config.process_mode || 'client',
      }])
    }
    setIsDirty(true)
  }

  const handleAddProxyGroup = () => {
    setProxyGroups([...proxyGroups, createDefaultFormState(`新代理组 ${proxyGroups.length + 1}`)])
    setIsDirty(true)
  }

  // Handle add proxy collections
  const handleAddProxyCollections = () => {
    setTargetProxyGroupIndex(0)
    // Always default to create-new-group mode so the option is immediately visible
    setCreateNewGroupMode(true)
    setGroupNameEdits({})
    setSelectedProxyCollections([])
    setIsProxyCollectionSelectorOpen(true)
  }

  const handleProxyCollectionsConfirm = () => {
    if (selectedProxyCollections.length === 0) {
      toast.error('请选择至少一个代理集合')
      return
    }

    const planInput = {
      selectedNames: selectedProxyCollections,
      nameEdits: groupNameEdits,
      existingGroupNames: proxyGroups.map((group) => group.name),
      existingSnapshots: providerSnapshots,
      collections: collectionSources,
    }

    if (createNewGroupMode) {
      const planned = planNewProxyGroupsFromCollections(planInput)
      if (!planned.ok) {
        toast.error(`代理组名称 "${planned.conflictName}" 已存在，请修改后再确定`)
        return
      }

      if (planned.snapshotsToAdd.length > 0) {
        setProviderSnapshots([...providerSnapshots, ...planned.snapshotsToAdd])
      }
      // 只追加新组。不写入「节点选择」或其他已有组。
      setProxyGroups([...proxyGroups, ...planned.groups])
      setSelectedProxyCollections([])
      setIsProxyCollectionSelectorOpen(false)
      setCreateNewGroupMode(false)
      setGroupNameEdits({})
      setIsDirty(true)
      toast.success(`已创建 ${planned.groups.length} 个代理组`)
      return
    }

    const snapshotsToAdd = snapshotsForSelectedCollections(
      selectedProxyCollections,
      providerSnapshots,
      collectionSources,
    )
    if (snapshotsToAdd.length > 0) {
      setProviderSnapshots([...providerSnapshots, ...snapshotsToAdd])
    }

    if (proxyGroups.length === 0) {
      const planned = planNewProxyGroupsFromCollections({
        ...planInput,
        nameEdits: {},
        existingGroupNames: [],
      })
      if (planned.ok) setProxyGroups(planned.groups)
    } else {
      const updatedGroups = [...proxyGroups]
      const targetGroup = updatedGroups[targetProxyGroupIndex]
      if (targetGroup) {
        updatedGroups[targetProxyGroupIndex] = appendCollectionsToProxyGroup(
          targetGroup,
          selectedProxyCollections,
        )
        setProxyGroups(updatedGroups)
      }
    }

    setSelectedProxyCollections([])
    setIsProxyCollectionSelectorOpen(false)
    setIsDirty(true)
    toast.success(`已添加 ${selectedProxyCollections.length} 个代理集合`)
  }

  // Handle preview
  const handlePreview = async () => {
    setIsPreviewLoading(true)
    try {
      let content = templateContent
      if (editorTab === 'visual') {
        content = applyVisualToContent(templateContent)
      }
      const response = await api.post('/api/admin/template-v3/preview', {
        template_content: content,
        proxies: nodesData || [],
      })
      setPreviewContent(response.data.content)
    } catch (error: any) {
      toast.error(error.response?.data?.error || '预览生成失败')
    } finally {
      setIsPreviewLoading(false)
    }
  }

  // Handle YAML content change
  const handleYamlChange = (value: string) => {
    setTemplateContent(value)
    setIsDirty(true)
  }

  // Replace markers with Chinese display names for preview
  const formatTemplateForDisplay = (content: string) => {
    return content
      .replace(new RegExp(PROXY_NODES_MARKER, 'g'), PROXY_NODES_DISPLAY)
      .replace(new RegExp(PROXY_PROVIDERS_MARKER, 'g'), PROXY_PROVIDERS_DISPLAY)
      .replace(new RegExp(REGION_PROXY_GROUPS_MARKER, 'g'), REGION_PROXY_GROUPS_DISPLAY)
  }

  // Table columns
  const columns: DataTableColumn<string>[] = [
    {
      header: '模板名称',
		cell: (name) => <span className="flex items-center gap-2 font-medium">{name}{(name === defaultTemplates?.default_template_filename || name === defaultTemplates?.default_surge_template_filename || name === defaultTemplates?.default_loon_template_filename || name === defaultTemplates?.default_qx_template_filename || name === defaultTemplates?.default_singbox_template_filename) && <Badge>默认</Badge>}</span>,
    },
    {
      header: '操作',
      cell: (name) => (
        <div className="flex items-center gap-1">
          <Button variant="ghost" size="icon" onClick={() => handleEdit(name)} title="编辑">
            <Pencil className="h-4 w-4" />
          </Button>
          <Button variant="ghost" size="icon" onClick={() => setSourceUpdating(name)} title={templateSources[name] ? `从链接更新：${templateSources[name]}` : '从链接更新'}>
            <RefreshCw className={cn('h-4 w-4', templateSources[name] && 'text-primary')} />
          </Button>
		  <Button variant="ghost" size="icon" onClick={() => handleListPreview(name)} title="预览">
            <Eye className="h-4 w-4" />
		  </Button>
		  <Button variant="ghost" size="icon" onClick={() => defaultMutation.mutate(name)} title="设为个人默认"><Star className="h-4 w-4" /></Button>
		  {profile?.role === 'admin' && <Button variant="ghost" size="icon" onClick={() => visibilityMutation.mutate(name)} title={visibility[name] ? '设为私有' : '公开给普通用户'}><Globe2 className={cn('h-4 w-4', visibility[name] && 'text-primary')} /></Button>}
          <Button variant="ghost" size="icon" onClick={() => handleDelete(name)} title="删除">
            <Trash2 className="h-4 w-4 text-destructive" />
          </Button>
        </div>
      ),
    },
  ]

  return (
    <div className="min-h-svh bg-background">
      <main className="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 pt-24">
      <Card>
        <CardHeader className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
          <div>
            <CardTitle>模板管理</CardTitle>
            <CardDescription>
              管理 Clash/Mihomo、Surge、Loon、Quantumult X 与 sing-box 模板，并设置个人默认模板
            </CardDescription>
          </div>
          <Button onClick={() => setIsUploadDialogOpen(true)} className="w-full sm:w-auto">
            <Plus className="h-4 w-4 mr-2" />
            新建模板
          </Button>
        </CardHeader>
        <CardContent>
          <div className="mb-4 grid gap-2 rounded-lg border bg-muted/30 p-3 text-sm sm:grid-cols-2">
            <div><span className="text-muted-foreground">个人默认 Clash：</span>{defaultTemplates?.default_template_filename || '未设置'}</div>
            <div><span className="text-muted-foreground">个人默认 Surge：</span>{defaultTemplates?.default_surge_template_filename || '未设置'}</div>
            <div><span className="text-muted-foreground">个人默认 Loon：</span>{defaultTemplates?.default_loon_template_filename || '未设置'}</div>
            <div><span className="text-muted-foreground">个人默认 Quantumult X：</span>{defaultTemplates?.default_qx_template_filename || '未设置'}</div>
            <div><span className="text-muted-foreground">个人默认 sing-box：</span>{defaultTemplates?.default_singbox_template_filename || '未设置'}</div>
          </div>
          <DataTable
            columns={columns}
            data={templates}
            getRowKey={(name) => name}
            emptyText="暂无模板，点击上方按钮创建"
            mobileCard={{
              header: (name) => <span className="font-medium text-base">{name}</span>,
              actions: (name) => (
                <div className="flex flex-wrap items-center gap-2 w-full justify-between px-2">
                  <Button variant="ghost" size="sm" onClick={() => handleEdit(name)} className="flex-1">
                    <Pencil className="h-4 w-4 mr-1.5" /> 编辑
                  </Button>
                  <Button variant="ghost" size="sm" onClick={() => setSourceUpdating(name)} className="flex-1">
                    <RefreshCw className={cn('h-4 w-4 mr-1.5', templateSources[name] && 'text-primary')} /> 从链接更新
                  </Button>
                  <Button variant="ghost" size="sm" onClick={() => handleListPreview(name)} className="flex-1">
                    <Eye className="h-4 w-4 mr-1.5" /> 预览
                  </Button>
                  <Button variant="ghost" size="sm" onClick={() => defaultMutation.mutate(name)} className="flex-1">
                    <Star className="h-4 w-4 mr-1.5" /> 默认
                  </Button>
                  {profile?.role === 'admin' && <Button variant="ghost" size="sm" onClick={() => visibilityMutation.mutate(name)} className="flex-1">
                    <Globe2 className={cn('h-4 w-4 mr-1.5', visibility[name] && 'text-primary')} /> {visibility[name] ? '公开' : '私有'}
                  </Button>}
                  <Button variant="ghost" size="sm" onClick={() => handleDelete(name)} className="flex-1 text-destructive hover:text-destructive hover:bg-destructive/10">
                    <Trash2 className="h-4 w-4 mr-1.5" /> 删除
                  </Button>
                </div>
              )
            }}
          />
        </CardContent>
      </Card>

      {/* Editor Dialog */}
      <Dialog open={isEditorOpen} onOpenChange={(open) => !open && handleCloseEditor()}>
        <DialogContent className={cn(
          "h-[90vh] flex flex-col",
          isMobile ? "!w-[95vw] !max-w-[95vw] p-4" : "!w-[85vw] !max-w-[85vw]"
        )} showCloseButton={false}>
          <DialogHeader className="flex-shrink-0">
            <div className={cn(
              "flex justify-between gap-4",
              isMobile ? "flex-col items-start" : "items-center"
            )}>
              <div>
                <DialogTitle className="break-all">{editingTemplateName}</DialogTitle>
                <DialogDescription>编辑模板配置</DialogDescription>
              </div>
              <div className={cn(
                "flex items-center gap-2",
                isMobile ? "w-full justify-between" : ""
              )}>
                {isDirty && <Badge variant="secondary">未保存</Badge>}
                <div className="flex gap-2">
                  <Button onClick={handleSave} disabled={updateMutation.isPending} size={isMobile ? "sm" : "default"}>
                    <Save className="h-4 w-4 mr-1 sm:mr-2" />
                    保存
                  </Button>
                  <Button variant="outline" onClick={handleCloseEditor} size={isMobile ? "sm" : "default"}>
                    关闭
                  </Button>
                </div>
              </div>
            </div>
          </DialogHeader>

          {/* Mobile: Preview below save button */}
          {isMobile && (
            <div className="flex-shrink-0 border-b pb-4 mt-2">
              <Collapsible open={isPreviewOpen} onOpenChange={setIsPreviewOpen}>
                <CollapsibleTrigger asChild>
                  <Button variant="outline" className="w-full h-8 text-sm">
                    {isPreviewOpen ? '收起配置预览' : '展开配置预览'}
                  </Button>
                </CollapsibleTrigger>
                <CollapsibleContent className="mt-4 h-[250px]">
                  <TemplatePreview
                    content={previewContent}
                    isLoading={isPreviewLoading}
                    onRefresh={handlePreview}
                    title="代理组配置"
                    className="h-full"
                  />
                </CollapsibleContent>
              </Collapsible>
            </div>
          )}

          <div className={cn(
            "flex-1 flex gap-4 overflow-hidden mt-4",
            isMobile ? "flex-col" : "flex-row"
          )}>
            {/* Editor Panel - Left column on tablet/desktop */}
            <div className={cn(
              "flex flex-col overflow-hidden",
              isMobile ? "w-full flex-1" : isTablet ? "w-[55%]" : "w-[40%]"
            )}>
              <Tabs value={editorTab} onValueChange={handleTabChange} className="flex flex-col h-full overflow-hidden">
				<TabsList className={cn("flex-shrink-0 w-full grid", isTextTemplate ? "grid-cols-1" : "grid-cols-2")}>
				  {!isTextTemplate && <TabsTrigger value="visual">可视化编辑</TabsTrigger>}
				  <TabsTrigger value="yaml">{isTextTemplate ? `${textTemplateLabel} 配置` : 'YAML 代码'}</TabsTrigger>
                </TabsList>

				{!isTextTemplate && <TabsContent value="visual" className="flex-1 min-h-0 overflow-hidden mt-4 flex flex-col data-[state=inactive]:hidden">
                  <ScrollArea className="flex-1 h-full">
                    <div className="space-y-3 pb-4 pr-3">
                      {/* Region Proxy Groups Toggle */}
                      <div className="flex items-center justify-between p-3 border rounded-lg bg-muted/30">
                        <div className="flex flex-col sm:flex-row sm:items-center gap-1 sm:gap-2">
                          <Label htmlFor="region-toggle" className="font-medium">开启区域代理组</Label>
                          <span className="text-xs text-muted-foreground">自动添加按地区分类的代理组</span>
                        </div>
                        <Switch
                          id="region-toggle"
                          checked={enableRegionProxyGroups}
                          onCheckedChange={handleRegionProxyGroupsToggle}
                        />
                      </div>

                      <div className="p-3 border rounded-lg bg-muted/30 space-y-2">
                        <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-1">
                          <Label className="font-medium">引用代理集合</Label>
                          <span className="text-xs text-muted-foreground">从订阅管理多选，保存为模板副本</span>
                        </div>
                        {proxyProviderConfigs.length === 0 ? (
                          <p className="text-xs text-muted-foreground">订阅管理里还没有代理集合</p>
                        ) : (
                          <div className="flex flex-wrap gap-2">
                            {proxyProviderConfigs.map(config => {
                              const selected = providerSnapshots.some(snapshot => snapshot.name === config.name)
                              return (
                                <Badge
                                  key={config.id}
                                  variant={selected ? 'default' : 'outline'}
                                  className="cursor-pointer"
                                  onClick={() => toggleProviderSnapshot(config)}
                                >
                                  {config.name}
                                  <span className="ml-1 opacity-70">{subscriptionName(config.external_subscription_id)}</span>
                                </Badge>
                              )
                            })}
                          </div>
                        )}
                        {providerSnapshots.length > 0 && (
                          <p className="text-xs text-muted-foreground">已快照 {providerSnapshots.length} 个，可在各代理组的顺序里引用</p>
                        )}
                      </div>

                      {proxyGroups.map((group, index) => (
                        <ProxyGroupEditor
                          key={index}
                          group={group}
                          index={index}
                          allGroupNames={proxyGroups.map(g => g.name)}
                          providerNames={providerSnapshots.map(snapshot => snapshot.name)}
                          onChange={handleProxyGroupChange}
                          onDelete={handleProxyGroupDelete}
                          onMoveUp={handleProxyGroupMoveUp}
                          onMoveDown={handleProxyGroupMoveDown}
                          isFirst={index === 0}
                          isLast={index === proxyGroups.length - 1}
                          showRegionToggle={enableRegionProxyGroups}
                          isRegionGroup={regionGroupNames.includes(group.name)}
                          variables={templateVariables}
                        />
                      ))}
                      <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                          <Button variant="outline" className="w-full mt-2">
                            <Plus className="h-4 w-4 mr-2" />
                            添加
                          </Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="center" className="w-48">
                          <DropdownMenuItem onClick={handleAddProxyGroup}>
                            <Plus className="h-4 w-4 mr-2" />
                            代理组
                          </DropdownMenuItem>
                          <DropdownMenuItem onClick={handleAddProxyCollections}>
                            <Plus className="h-4 w-4 mr-2" />
                            代理集合
                          </DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </div>
                  </ScrollArea>
				</TabsContent>}

                <TabsContent value="yaml" className="flex-1 min-h-0 overflow-hidden mt-4 flex flex-col data-[state=inactive]:hidden">
                  <Textarea
                    value={templateContent}
                    onChange={(e) => handleYamlChange(e.target.value)}
                    className="flex-1 font-mono text-xs sm:text-sm resize-none p-4"
					placeholder={isSurgeTemplate ? 'Surge .conf 配置内容...' : isLoonTemplate ? 'Loon .lcf 配置内容...' : isQXTemplate ? 'Quantumult X .qx 配置内容...' : isSingboxTemplate ? 'sing-box .json 配置内容...' : 'YAML 内容...'}
                  />
                </TabsContent>
              </Tabs>
            </div>

            {/* Preview Panel - Right column(s) on tablet/desktop */}
            {!isMobile && (
              <div className={cn(
                "border-l pl-4 flex overflow-hidden",
                isTablet ? "w-[45%]" : "w-[60%]"
              )}>
                <TemplatePreview
                  content={previewContent}
                  isLoading={isPreviewLoading}
                  onRefresh={handlePreview}
                  className="flex-1 h-full"
                  title="代理组配置"
                />
              </div>
            )}
          </div>
        </DialogContent>
      </Dialog>

      {/* Upload Dialog */}
      <TemplateUploadDialog
        open={isUploadDialogOpen}
        onOpenChange={setIsUploadDialogOpen}
        onUpload={(file) => uploadMutation.mutate(file)}
        onCreate={(name, content, sourceUrl) => createMutation.mutate({ name, content, sourceUrl })}
        isLoading={uploadMutation.isPending || createMutation.isPending}
      />

      {/* Proxy Collection Selector Dialog */}
      <Dialog open={isProxyCollectionSelectorOpen} onOpenChange={(open) => {
        if (!open) {
          setSelectedProxyCollections([])
          setCreateNewGroupMode(true)
          setGroupNameEdits({})
          setTargetProxyGroupIndex(0)
        }
        setIsProxyCollectionSelectorOpen(open)
      }}>
        <DialogContent className="max-w-lg">
          <DialogHeader>
            <DialogTitle>选择代理集合</DialogTitle>
            <DialogDescription>选择要添加到模板的代理集合（订阅）</DialogDescription>
          </DialogHeader>
          <ScrollArea className="max-h-[50vh]">
            <div className="space-y-2 p-1">
              {proxyProviderConfigs && proxyProviderConfigs.length > 0 ? (
                proxyProviderConfigs.map((collection: any) => {
                  const sub = externalSubs.find(s => s.id === collection.external_subscription_id)
                  const isChecked = selectedProxyCollections.includes(collection.name)
                  const editedName = groupNameEdits[collection.name] !== undefined
                    ? groupNameEdits[collection.name]
                    : collection.name
                  const finalName = resolveNewProxyGroupName(
                    collection.name,
                    groupNameEdits[collection.name],
                  )
                  const isConflict = createNewGroupMode && isChecked && newGroupNameConflicts.has(finalName)
                  return (
                    <div key={collection.id} className="border rounded-lg overflow-hidden">
                      <label className="flex items-center gap-3 p-3 cursor-pointer hover:bg-accent/50 transition-colors">
                        <input
                          type="checkbox"
                          checked={isChecked}
                          onChange={(e) => {
                            const collectionName = collection.name
                            if (e.target.checked) {
                              setSelectedProxyCollections([...selectedProxyCollections, collectionName])
                            } else {
                              setSelectedProxyCollections(selectedProxyCollections.filter(c => c !== collectionName))
                              const { [collectionName]: _removed, ...rest } = groupNameEdits
                              setGroupNameEdits(rest)
                            }
                          }}
                          className="h-4 w-4"
                        />
                        <div className="flex-1 min-w-0">
                          <div className="font-medium truncate">{collection.name}</div>
                          {sub && (
                            <div className="text-xs text-muted-foreground truncate">来自订阅: {sub.name}</div>
                          )}
                        </div>
                      </label>
                      {createNewGroupMode && isChecked && (
                        <div className="flex items-center gap-2 px-3 pb-2 bg-muted/20">
                          <span className="text-xs text-muted-foreground whitespace-nowrap">新组名：</span>
                          <Input
                            value={editedName}
                            onChange={(e) => {
                              setGroupNameEdits({ ...groupNameEdits, [collection.name]: e.target.value })
                            }}
                            className={cn('text-sm h-7', isConflict && 'border-red-500 focus-visible:ring-red-500')}
                            placeholder={collection.name}
                          />
                          {isConflict && (
                            <span className="text-xs text-red-500 whitespace-nowrap">重名</span>
                          )}
                        </div>
                      )}
                    </div>
                  )
                })
              ) : (
                <div className="text-center text-muted-foreground py-8">
                  暂无代理集合，请先在订阅管理中添加订阅
                </div>
              )}
            </div>
          </ScrollArea>

          <div className="border-t pt-3 space-y-2 px-1">
            <label className="flex items-center gap-2 cursor-pointer select-none">
              <input
                type="radio"
                name="proxy-add-mode"
                checked={createNewGroupMode}
                onChange={() => setCreateNewGroupMode(true)}
                className="h-4 w-4"
              />
              <span className="text-sm font-medium">新增代理组，加入当前模板</span>
            </label>
            <label className="flex items-center gap-2 cursor-pointer select-none">
              <input
                type="radio"
                name="proxy-add-mode"
                checked={!createNewGroupMode}
                onChange={() => setCreateNewGroupMode(false)}
                className="h-4 w-4"
              />
              <span className="text-sm font-medium">添加到已有代理组</span>
            </label>
            {!createNewGroupMode && (
              proxyGroups.length > 0 ? (
                <div className="ml-6 space-y-1 mt-1">
                  {proxyGroups.map((group, index) => (
                    <label key={index} className="flex items-center gap-2 cursor-pointer p-1.5 rounded hover:bg-accent/50 select-none">
                      <input
                        type="radio"
                        name="target-group"
                        checked={targetProxyGroupIndex === index}
                        onChange={() => setTargetProxyGroupIndex(index)}
                        className="h-4 w-4"
                      />
                      <span className="text-sm">{group.name}</span>
                    </label>
                  ))}
                </div>
              ) : (
                <p className="ml-6 text-xs text-muted-foreground mt-1">模板里还没有代理组</p>
              )
            )}
          </div>

          <DialogFooter>
            <Button variant="outline" onClick={() => {
              setSelectedProxyCollections([])
              setIsProxyCollectionSelectorOpen(false)
              setCreateNewGroupMode(true)
              setGroupNameEdits({})
              setTargetProxyGroupIndex(0)
            }}>
              取消
            </Button>
            <Button
              onClick={handleProxyCollectionsConfirm}
              disabled={
                selectedProxyCollections.length === 0 ||
                (createNewGroupMode && newGroupNameConflicts.size > 0) ||
                (!createNewGroupMode && proxyGroups.length === 0)
              }
              title={
                createNewGroupMode && newGroupNameConflicts.size > 0
                  ? '存在重名的代理组'
                  : !createNewGroupMode && proxyGroups.length === 0
                    ? '模板里还没有代理组'
                    : ''
              }
            >
              确定{selectedProxyCollections.length > 0 ? ` (${selectedProxyCollections.length})` : ''}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* 从链接更新对话框 */}
      <TemplateSourceUpdateDialog
        name={sourceUpdating}
        sourceUrl={sourceUpdating ? templateSources[sourceUpdating] : ''}
        onClose={() => setSourceUpdating(null)}
      />

      {/* List Preview Dialog */}
      <Dialog open={listPreviewOpen} onOpenChange={setListPreviewOpen}>
        <DialogContent className={cn(
          "h-[85vh] flex flex-col",
          isMobile ? "!w-[95vw] !max-w-[95vw] p-4" : "!w-[90vw] !max-w-[90vw]"
        )} showCloseButton={false}>
          <DialogHeader className="flex-shrink-0">
            <div className="flex items-center justify-between">
              <div>
                <DialogTitle className="break-all truncate w-[200px] sm:w-auto">预览: {listPreviewTemplateName}</DialogTitle>
                <DialogDescription className="hidden sm:block">左侧为模板配置，右侧为最终订阅配置</DialogDescription>
              </div>
              <Button variant="outline" onClick={() => setListPreviewOpen(false)} size={isMobile ? "sm" : "default"}>
                关闭
              </Button>
            </div>
          </DialogHeader>
          <div className={cn("flex-1 overflow-hidden flex gap-4", isMobile ? "flex-col" : "flex-row")}>
            {listPreviewLoading ? (
              <div className="flex items-center justify-center w-full h-full">
                <span className="text-muted-foreground">正在生成预览...</span>
              </div>
            ) : (
              <>
                {/* Left: Template Config */}
                <div className={cn("flex flex-col overflow-hidden", isMobile ? "h-1/2 w-full" : "w-1/2")}>
                  <div className="text-sm font-medium mb-2 text-muted-foreground">模板配置</div>
                  <Card className="flex-1 overflow-hidden">
                    <ScrollArea className="h-full">
                      <pre className="text-xs p-2 sm:p-4 font-mono whitespace-pre-wrap break-all">
                        {formatTemplateForDisplay(listPreviewTemplateContent)}
                      </pre>
                    </ScrollArea>
                  </Card>
                </div>
                {/* Right: Final Subscription Config */}
                <div className={cn("flex flex-col overflow-hidden", isMobile ? "h-1/2 w-full" : "w-1/2")}>
                  <div className="text-sm font-medium mb-2 text-muted-foreground">最终订阅配置</div>
                  <Card className="flex-1 overflow-hidden">
                    <ScrollArea className="h-full">
                      <pre className="text-xs p-2 sm:p-4 font-mono whitespace-pre-wrap break-all">
                        {listPreviewContent}
                      </pre>
                    </ScrollArea>
                  </Card>
                </div>
              </>
            )}
          </div>
        </DialogContent>
      </Dialog>

      {/* Delete Confirmation Dialog */}
      <AlertDialog open={isDeleteDialogOpen} onOpenChange={setIsDeleteDialogOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>确认删除</AlertDialogTitle>
            <AlertDialogDescription>
              确定要删除模板 "{deletingTemplateName}" 吗？此操作无法撤销。
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => deletingTemplateName && deleteMutation.mutate(deletingTemplateName)}
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            >
              删除
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Rename Dialog */}
      <Dialog open={isRenameDialogOpen} onOpenChange={setIsRenameDialogOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>重命名模板</DialogTitle>
            <DialogDescription>输入新的模板名称</DialogDescription>
          </DialogHeader>
          <div className="py-4">
            <Input
              value={newTemplateName}
              onChange={(e) => setNewTemplateName(e.target.value)}
              placeholder="新模板名称"
            />
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setIsRenameDialogOpen(false)}>
              取消
            </Button>
            <Button
              onClick={() => renamingTemplate && renameMutation.mutate({ oldName: renamingTemplate, newName: newTemplateName })}
              disabled={renameMutation.isPending || !newTemplateName.trim()}
            >
              确认
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Close Confirmation Dialog */}
      <AlertDialog open={isCloseConfirmOpen} onOpenChange={setIsCloseConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>确认关闭</AlertDialogTitle>
            <AlertDialogDescription>
              有未保存的更改，确定要关闭吗？
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction onClick={doCloseEditor}>
              确定关闭
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Missing proxies filter confirmation */}
      <AlertDialog
        open={missingProxyPrompt !== null}
        onOpenChange={(open) => {
          if (!open) void handleDeclineFilterMissing()
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>发现代理组引用了不存在的节点</AlertDialogTitle>
            <AlertDialogDescription asChild>
              <div className="space-y-2 text-sm">
                <p>这些名字是写在模板 proxies 里的，订阅同步少了节点不会自动改模板。</p>
                <p>过滤只会从模板里删掉下面列出的名字，不动 use、filter、exclude-filter 和代理集合副本。</p>
              </div>
            </AlertDialogDescription>
          </AlertDialogHeader>
          <div className="max-h-64 space-y-3 overflow-y-auto text-sm">
            {missingProxyPrompt?.plan.map((item) => (
              <div key={item.group} className="space-y-1">
                <div className="font-medium break-all">代理组「{item.group}」将删除：</div>
                <ul className="list-disc space-y-0.5 pl-5 break-all text-muted-foreground">
                  {item.names.map((name) => (
                    <li key={name}>{name}</li>
                  ))}
                </ul>
                {item.becomesEmpty && (
                  <div className="text-destructive">删完后这个组会是空的，保存后仍会报错</div>
                )}
              </div>
            ))}
          </div>
          <AlertDialogFooter>
            <AlertDialogCancel>先不改</AlertDialogCancel>
            <AlertDialogAction onClick={() => void handleConfirmFilterMissing()}>过滤并保存</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Draft Recovery Dialog */}
      <AlertDialog open={isDraftRecoveryOpen} onOpenChange={setIsDraftRecoveryOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>恢复本地缓存</AlertDialogTitle>
            <AlertDialogDescription>
              检测到未保存的本地缓存，是否恢复？
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel onClick={handleDiscardDraft}>放弃</AlertDialogCancel>
            <AlertDialogAction onClick={handleRecoverDraft}>恢复</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
      </main>
    </div>
  )
}
