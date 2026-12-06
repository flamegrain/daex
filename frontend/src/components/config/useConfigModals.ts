import { ref, computed, type Ref } from 'vue'
import { apiFetch } from '../../utils/apiClient'
import { t } from '../../composables/useSettings'
import { toast, askConfirm } from '../../composables/useToast'
import type { RoutingPreset } from '../../utils/routingPresets'
import {
  buildCompositeFilterExpression,
  parseCompositeFilterExpression,
  matchNodesByFilterLines,
  normalizeKeywordList
} from '../../utils/groupFilterMatcher'
import type {
  DaeConfigModel,
  ConfigNodeItem,
  ConfigGroupItem,
  ConfigRouteRule,
  ConfigSubItem,
  OverviewNodeItem,
  OverviewSubItem,
  EditingGroupState,
  ConditionBuilderItem
} from './types'

export function useConfigModals(params: {
  configModel: Ref<DaeConfigModel>
  isDirty: Ref<boolean>
  routingPresetsList: Ref<RoutingPreset[]>
  syncModelToCode: () => Promise<void>
}) {
  const { configModel, isDirty, routingPresetsList, syncModelToCode } = params

  // Node Modal
  const showNodeModal = ref(false)
  const nodeModalMode = ref<'add' | 'edit'>('add')
  const editingNode = ref<ConfigNodeItem>({
    key: '',
    url: '',
    protocol: '',
    name: '',
    address: '',
    port: ''
  })

  function openAddNode() {
    nodeModalMode.value = 'add'
    editingNode.value = {
      key: 'custom_node_' + (configModel.value.nodes.length + 1),
      url: '',
      protocol: 'VLESS',
      name: '',
      address: '',
      port: '443'
    }
    showNodeModal.value = true
  }

  function openEditNode(node: ConfigNodeItem) {
    nodeModalMode.value = 'edit'
    editingNode.value = { ...node }
    showNodeModal.value = true
  }

  function saveNodeModal() {
    if (!editingNode.value.key || !editingNode.value.url) {
      toast.warn(t('config.node_key_url_req'))
      return
    }
    if (nodeModalMode.value === 'add') {
      configModel.value.nodes.push({ ...editingNode.value })
    } else {
      const idx = configModel.value.nodes.findIndex(n => n.key === editingNode.value.key)
      if (idx >= 0) configModel.value.nodes[idx] = { ...editingNode.value }
    }
    showNodeModal.value = false
    isDirty.value = true
    void syncModelToCode()
  }

  async function deleteNode(key: string) {
    if (!(await askConfirm(t('config.confirm_delete_node', { key })))) return
    configModel.value.nodes = configModel.value.nodes.filter(n => n.key !== key)
    isDirty.value = true
    void syncModelToCode()
  }

  // Group Modal & overview linkage
  const overviewNodes = ref<OverviewNodeItem[]>([])
  const overviewSubscriptions = ref<OverviewSubItem[]>([])
  const loadingOverview = ref(false)

  async function fetchNodesOverview() {
    loadingOverview.value = true
    try {
      const res = await apiFetch('/api/nodes/overview')
      if (res.ok) {
        const data = await res.json()
        overviewNodes.value = data.nodes || []
        overviewSubscriptions.value = data.subscriptions || []
      }
    } catch (e) {
      console.error('Failed to fetch nodes overview in config view:', e)
    } finally {
      loadingOverview.value = false
    }
  }

  const availableSubscriptions = computed<OverviewSubItem[]>(() => {
    const map = new Map<string, OverviewSubItem>()
    for (const s of overviewSubscriptions.value) {
      map.set(s.tag, { tag: s.tag, url: s.url, nodeCount: s.nodeCount || 0 })
    }
    for (const s of configModel.value.subscriptions) {
      if (!map.has(s.tag)) map.set(s.tag, { tag: s.tag, url: s.url, nodeCount: 0 })
    }
    return Array.from(map.values())
  })

  const availableNodes = computed<OverviewNodeItem[]>(() => {
    const map = new Map<string, OverviewNodeItem>()
    for (const n of overviewNodes.value) map.set(n.key, n)
    for (const n of configModel.value.nodes) {
      if (!map.has(n.key)) {
        map.set(n.key, {
          key: n.key,
          name: n.name || n.key,
          protocol: n.protocol || 'TCP',
          address: n.address || '',
          port: n.port || '',
          country: '自建',
          flag: '🛡️',
          active: true,
          latency: 15
        })
      }
    }
    return Array.from(map.values())
  })

  const showGroupModal = ref(false)
  const groupModalMode = ref<'add' | 'edit'>('add')
  const nodeSearchQuery = ref('')
  const editingGroup = ref<EditingGroupState>({
    name: '',
    sourceType: 'sub',
    selectedSubTag: '',
    includeKeywordsText: '',
    excludeKeywordsText: '',
    selectedNodeKeys: [],
    policyMode: 'min_moving_avg',
    fixedNodeIndex: 0,
    customFilterText: ''
  })

  const generatedFilters = computed(() => {
    if (editingGroup.value.sourceType === 'sub') {
      const expr = buildCompositeFilterExpression({
        subTag: editingGroup.value.selectedSubTag,
        includeKeywords: normalizeKeywordList(editingGroup.value.includeKeywordsText),
        excludeKeywords: normalizeKeywordList(editingGroup.value.excludeKeywordsText)
      })
      return expr ? [expr] : []
    }
    if (editingGroup.value.sourceType === 'nodes') {
      return editingGroup.value.selectedNodeKeys.length > 0 ? [`name(${editingGroup.value.selectedNodeKeys.join(', ')})`] : []
    }
    return editingGroup.value.customFilterText
      .split('\n')
      .map(s => s.trim().replace(/^filter:\s*/, ''))
      .filter(Boolean)
  })

  const groupCandidateNodes = computed<OverviewNodeItem[]>(() => {
    if (editingGroup.value.sourceType === 'nodes') {
      return editingGroup.value.selectedNodeKeys
        .map(k => availableNodes.value.find(n => n.key === k))
        .filter(Boolean) as OverviewNodeItem[]
    }
    const singleSubFallback = availableSubscriptions.value.length === 1
    return matchNodesByFilterLines(availableNodes.value, generatedFilters.value, singleSubFallback)
  })

  const filteredAllNodes = computed<OverviewNodeItem[]>(() => {
    const q = nodeSearchQuery.value.trim().toLowerCase()
    if (!q) return availableNodes.value
    return availableNodes.value.filter(
      n =>
        n.name.toLowerCase().includes(q) ||
        n.key.toLowerCase().includes(q) ||
        n.protocol.toLowerCase().includes(q) ||
        n.address.toLowerCase().includes(q)
    )
  })

  const generatedPolicyString = computed(() =>
    editingGroup.value.policyMode === 'fixed' ? `fixed(${editingGroup.value.fixedNodeIndex})` : editingGroup.value.policyMode
  )

  const groupDaePreview = computed(() => {
    const name = editingGroup.value.name.trim() || 'my_group'
    const pol = generatedPolicyString.value
    const filts = generatedFilters.value.map(f => `        filter: ${f}`).join('\n') || '        # 未设定过滤规则'
    return `group {\n    ${name} {\n${filts}\n        policy: ${pol}\n    }\n}`
  })

  function toggleSelectNodeKey(key: string) {
    const idx = editingGroup.value.selectedNodeKeys.indexOf(key)
    if (idx >= 0) editingGroup.value.selectedNodeKeys.splice(idx, 1)
    else editingGroup.value.selectedNodeKeys.push(key)
    if (editingGroup.value.fixedNodeIndex >= editingGroup.value.selectedNodeKeys.length) {
      editingGroup.value.fixedNodeIndex = 0
    }
  }

  function selectAllFilteredNodes() {
    const keys = filteredAllNodes.value.map(n => n.key)
    editingGroup.value.selectedNodeKeys = Array.from(new Set([...editingGroup.value.selectedNodeKeys, ...keys]))
  }

  function clearSelectedNodes() {
    editingGroup.value.selectedNodeKeys = []
    editingGroup.value.fixedNodeIndex = 0
  }

  async function openAddGroup() {
    await fetchNodesOverview()
    groupModalMode.value = 'add'
    const defaultSub = availableSubscriptions.value[0]?.tag || ''
    editingGroup.value = {
      name: '',
      sourceType: defaultSub ? 'sub' : availableNodes.value.length > 0 ? 'nodes' : 'custom',
      selectedSubTag: defaultSub,
      includeKeywordsText: '',
      excludeKeywordsText: '',
      selectedNodeKeys: availableNodes.value.slice(0, 3).map(n => n.key),
      policyMode: 'min_moving_avg',
      fixedNodeIndex: 0,
      customFilterText: ''
    }
    nodeSearchQuery.value = ''
    showGroupModal.value = true
  }

  async function openEditGroup(g: ConfigGroupItem) {
    await fetchNodesOverview()
    groupModalMode.value = 'edit'
    let sourceType: 'sub' | 'nodes' | 'custom' = 'custom'
    let selectedSubTag = ''
    let includeKeywordsText = ''
    let excludeKeywordsText = ''
    let selectedNodeKeys: string[] = []
    const customFilterText = (g.filters || []).join('\n')

    if (g.filters && g.filters.length === 1) {
      const first = g.filters[0].trim()
      const parsedComp = parseCompositeFilterExpression(first)
      if (parsedComp && (parsedComp.subTag || parsedComp.includeKeywords.length > 0 || parsedComp.excludeKeywords.length > 0)) {
        sourceType = 'sub'
        selectedSubTag = parsedComp.subTag
        includeKeywordsText = parsedComp.includeKeywords.join(', ')
        excludeKeywordsText = parsedComp.excludeKeywords.join(', ')
      } else if (first.startsWith('name(') && first.endsWith(')') && !first.includes('keyword:')) {
        sourceType = 'nodes'
        selectedNodeKeys = first.slice(5, -1).split(',').map(s => s.trim().replace(/['"]/g, '')).filter(Boolean)
      }
    }

    let policyMode: EditingGroupState['policyMode'] = 'min_moving_avg'
    let fixedNodeIndex = 0
    const pol = (g.policy || '').trim()
    if (pol.startsWith('fixed(') && pol.endsWith(')')) {
      policyMode = 'fixed'
      fixedNodeIndex = parseInt(pol.slice(6, -1).trim(), 10) || 0
    } else if (['min_moving_avg', 'min_avg10', 'min', 'random'].includes(pol)) {
      policyMode = pol as EditingGroupState['policyMode']
    }

    editingGroup.value = {
      name: g.name,
      sourceType,
      selectedSubTag: selectedSubTag || availableSubscriptions.value[0]?.tag || '',
      includeKeywordsText,
      excludeKeywordsText,
      selectedNodeKeys,
      policyMode,
      fixedNodeIndex,
      customFilterText
    }
    nodeSearchQuery.value = ''
    showGroupModal.value = true
  }

  function saveGroupModal() {
    const name = editingGroup.value.name.trim()
    if (!name) {
      toast.warn(t('config.group_name_req'))
      return
    }
    if (!/^[a-zA-Z0-9_\-]+$/.test(name)) {
      toast.warn(t('config.group_name_invalid'))
      return
    }
    if (groupModalMode.value === 'add' && configModel.value.groups.some(g => g.name === name)) {
      toast.warn(t('config.group_name_duplicate', { name }))
      return
    }
    const filters = generatedFilters.value
    if (filters.length === 0) {
      toast.warn(t('config.group_source_required'))
      return
    }
    const groupItem: ConfigGroupItem = { name, policy: generatedPolicyString.value, filters }
    if (groupModalMode.value === 'add') {
      configModel.value.groups.push(groupItem)
    } else {
      const idx = configModel.value.groups.findIndex(g => g.name === name)
      if (idx >= 0) configModel.value.groups[idx] = groupItem
      else configModel.value.groups.push(groupItem)
    }
    showGroupModal.value = false
    isDirty.value = true
    void syncModelToCode()
  }

  async function deleteGroup(name: string) {
    if (!(await askConfirm(t('config.confirm_delete_group', { name })))) return
    configModel.value.groups = configModel.value.groups.filter(g => g.name !== name)
    isDirty.value = true
    void syncModelToCode()
  }

  // Route Modal & Condition Builder
  const showRouteModal = ref(false)
  const routeModalMode = ref<'add' | 'edit'>('add')
  const routeModalTab = ref<'form' | 'guide'>('form')
  const routeInputMode = ref<'preset' | 'builder' | 'custom'>('preset')
  const selectedPresetId = ref<string>('lan-private')
  const builderItems = ref<ConditionBuilderItem[]>([{ not: false, type: 'domain', modifier: 'geosite', value: 'cn' }])
  const editingRoute = ref({ condition: '', target: 'proxy', customTarget: '', index: -1 })

  function addBuilderItem() {
    builderItems.value.push({ not: false, type: 'domain', modifier: 'geosite', value: '' })
    updateConditionFromBuilder()
  }

  function removeBuilderItem(idx: number) {
    if (builderItems.value.length > 1) {
      builderItems.value.splice(idx, 1)
      updateConditionFromBuilder()
    }
  }

  function updateConditionFromBuilder() {
    const parts: string[] = []
    for (const item of builderItems.value) {
      const val = item.value.trim()
      if (!val) continue
      let sub = ''
      if (item.type === 'domain') {
        sub = item.modifier && item.modifier !== 'none' ? `domain(${item.modifier}:${val})` : `domain(${val})`
      } else if (item.type === 'dip') {
        sub = item.modifier === 'geoip' ? `dip(geoip:${val})` : `dip(${val})`
      } else if (item.type === 'mac') {
        sub = `mac('${val}')`
      } else {
        sub = `${item.type}(${val})`
      }
      if (sub) parts.push((item.not ? '!' : '') + sub)
    }
    editingRoute.value.condition = parts.join(' && ')
  }

  function applyPreset(presetId: string) {
    selectedPresetId.value = presetId
    const p = routingPresetsList.value.find(x => x.id === presetId)
    if (!p) return
    editingRoute.value.condition = p.condition
    if (!editingRoute.value.target || editingRoute.value.target === 'proxy' || editingRoute.value.target === 'direct') {
      editingRoute.value.target = p.recommendedTarget
    }
  }

  function applyExampleToRoute(ex: { code: string; explain: string }, recTarget = 'direct') {
    editingRoute.value.condition = ex.code
    editingRoute.value.target = recTarget
    routeInputMode.value = 'custom'
    routeModalTab.value = 'form'
  }

  function openAddRoute() {
    routeModalMode.value = 'add'
    routeModalTab.value = 'form'
    routeInputMode.value = 'preset'
    selectedPresetId.value = 'lan-private'
    editingRoute.value = { condition: 'dip(geoip:private)', target: 'direct', customTarget: '', index: -1 }
    builderItems.value = [{ not: false, type: 'domain', modifier: 'geosite', value: 'cn' }]
    showRouteModal.value = true
  }

  function openEditRoute(r: ConfigRouteRule, idx: number) {
    routeModalMode.value = 'edit'
    routeModalTab.value = 'form'
    const knownBuiltins = ['direct', 'must_direct', 'block', 'proxy']
    const groupNames = configModel.value.groups.map(g => g.name)
    let targetVal = r.target
    let customVal = ''
    if (!knownBuiltins.includes(r.target) && !groupNames.includes(r.target)) {
      targetVal = '__custom__'
      customVal = r.target
    }
    const matchedPreset = routingPresetsList.value.find(p => p.condition === r.condition)
    if (matchedPreset) {
      routeInputMode.value = 'preset'
      selectedPresetId.value = matchedPreset.id
    } else {
      routeInputMode.value = 'custom'
    }
    editingRoute.value = { condition: r.condition, target: targetVal, customTarget: customVal, index: idx }
    showRouteModal.value = true
  }

  function saveRouteModal() {
    if (routeInputMode.value === 'builder') updateConditionFromBuilder()
    let finalTarget = editingRoute.value.target
    if (finalTarget === '__custom__') finalTarget = editingRoute.value.customTarget.trim()
    if (!editingRoute.value.condition || !finalTarget) {
      toast.warn(t('routing.condition_target_required'))
      return
    }
    const item: ConfigRouteRule = { condition: editingRoute.value.condition.trim(), target: finalTarget }
    if (routeModalMode.value === 'add') {
      configModel.value.routingRules.push(item)
    } else if (editingRoute.value.index >= 0) {
      configModel.value.routingRules[editingRoute.value.index] = item
    }
    showRouteModal.value = false
    isDirty.value = true
    void syncModelToCode()
  }

  function deleteRoute(idx: number) {
    configModel.value.routingRules.splice(idx, 1)
    isDirty.value = true
    void syncModelToCode()
  }

  function moveRouteUp(idx: number) {
    if (idx <= 0) return
    const rules = configModel.value.routingRules
    ;[rules[idx - 1], rules[idx]] = [rules[idx], rules[idx - 1]]
    isDirty.value = true
    void syncModelToCode()
  }

  function moveRouteDown(idx: number) {
    const rules = configModel.value.routingRules
    if (idx >= rules.length - 1) return
    ;[rules[idx], rules[idx + 1]] = [rules[idx + 1], rules[idx]]
    isDirty.value = true
    void syncModelToCode()
  }

  function duplicateRoute(idx: number) {
    const rule = configModel.value.routingRules[idx]
    configModel.value.routingRules.splice(idx + 1, 0, { ...rule })
    isDirty.value = true
    void syncModelToCode()
  }

  function fixMissingPrivateBypass() {
    configModel.value.routingRules.unshift({ condition: 'dip(geoip:private)', target: 'direct' })
    isDirty.value = true
    void syncModelToCode()
  }

  function fixFallbackOrder() {
    const rules = configModel.value.routingRules
    const fbIdx = rules.findIndex(r => r.condition.trim() === 'fallback')
    if (fbIdx >= 0 && fbIdx < rules.length - 1) {
      const [fbRule] = rules.splice(fbIdx, 1)
      rules.push(fbRule)
      isDirty.value = true
      void syncModelToCode()
    }
  }

  // Subscription Modal
  const showSubModal = ref(false)
  const editingSub = ref<ConfigSubItem>({ tag: '', url: '' })

  function openAddSub() {
    editingSub.value = { tag: 'sub_' + (configModel.value.subscriptions.length + 1), url: '' }
    showSubModal.value = true
  }

  function saveSubModal() {
    if (!editingSub.value.tag || !editingSub.value.url) return
    configModel.value.subscriptions.push({ ...editingSub.value })
    showSubModal.value = false
    isDirty.value = true
    void syncModelToCode()
  }

  function deleteSub(tag: string) {
    configModel.value.subscriptions = configModel.value.subscriptions.filter(s => s.tag !== tag)
    isDirty.value = true
    void syncModelToCode()
  }

  return {
    showNodeModal,
    nodeModalMode,
    editingNode,
    openAddNode,
    openEditNode,
    saveNodeModal,
    deleteNode,

    fetchNodesOverview,
    availableNodes,
    availableSubscriptions,
    groupCandidateNodes,
    filteredAllNodes,
    groupDaePreview,
    showGroupModal,
    groupModalMode,
    nodeSearchQuery,
    editingGroup,
    toggleSelectNodeKey,
    selectAllFilteredNodes,
    clearSelectedNodes,
    openAddGroup,
    openEditGroup,
    saveGroupModal,
    deleteGroup,

    showRouteModal,
    routeModalMode,
    routeModalTab,
    routeInputMode,
    selectedPresetId,
    builderItems,
    editingRoute,
    addBuilderItem,
    removeBuilderItem,
    updateConditionFromBuilder,
    applyPreset,
    applyExampleToRoute,
    openAddRoute,
    openEditRoute,
    saveRouteModal,
    deleteRoute,
    moveRouteUp,
    moveRouteDown,
    duplicateRoute,
    fixMissingPrivateBypass,
    fixFallbackOrder,

    showSubModal,
    editingSub,
    openAddSub,
    saveSubModal,
    deleteSub
  }
}
