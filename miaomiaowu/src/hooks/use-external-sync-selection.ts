import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'

import type { ExternalSyncCandidate, ExternalSyncSelection } from '@/components/external-sync-node-dialog'
import { api } from '@/lib/api'

interface ExternalSyncResult {
  session_id?: string
  new_nodes?: ExternalSyncCandidate[]
  failures?: string[] | null
  message?: string
}

export function useExternalSyncSelection() {
  const queryClient = useQueryClient()
  const [selection, setSelection] = useState<ExternalSyncSelection | null>(null)
  const present = (data: ExternalSyncResult, toastId?: string | number) => {
    const nodes = data.new_nodes ?? []
    const sessionId = data.session_id
    const hasSelection = sessionId && nodes.length > 0
    if (hasSelection) {
      setSelection({ sessionId, nodes, selectedIds: new Set(nodes.map(node => node.id)) })
    }
    if (data.failures?.length) {
      toast.warning(data.message || data.failures.join('；'), { id: toastId, duration: 8000 })
    } else if (!hasSelection) {
      toast.success(data.message || '外部订阅同步成功', { id: toastId })
    } else if (toastId !== undefined) {
      toast.success('已有节点已更新，请选择新增节点', { id: toastId })
    }
  }
  const confirm = useMutation({
    mutationFn: async () => selection && (await api.post('/api/admin/sync-external-subscriptions/confirm', { session_id: selection.sessionId, candidate_ids: [...selection.selectedIds] })).data,
    onSuccess: data => {
      setSelection(null)
      queryClient.invalidateQueries({ queryKey: ['nodes'] })
      queryClient.invalidateQueries({ queryKey: ['external-subscriptions'] })
      if (data?.message) toast.success(data.message)
    },
    onError: (error: any) => toast.error(error.response?.data?.error || '保存新增节点失败'),
  })
  return { selection, present, setSelectedIds: (ids: Set<string>) => setSelection(current => current ? { ...current, selectedIds: ids } : current), cancel: () => setSelection(null), confirm: () => confirm.mutate(), confirming: confirm.isPending }
}
