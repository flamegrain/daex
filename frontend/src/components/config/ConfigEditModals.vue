<script setup lang="ts">
import { ref, watch } from 'vue'
import {
  Layers,
  Radio,
  Server,
  Code,
  AlertCircle,
  Search,
  Crosshair,
  Zap,
  Sliders,
  BookOpen,
  Sparkles,
  FileCode,
  Info,
  Trash2,
  Plus,
  Copy,
  Link2,
  ArrowRight
} from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import {
  REGION_FILTER_PRESETS,
  INFO_NODE_EXCLUDE_KEYWORDS,
  normalizeKeywordList
} from '../../utils/groupFilterMatcher'
import type { RoutingPreset, SyntaxDocSection } from '../../utils/routingPresets'
import type {
  ConfigNodeItem,
  ConfigGroupItem,
  ConfigSubItem,
  OverviewNodeItem,
  OverviewSubItem,
  EditingGroupState,
  ConditionBuilderItem
} from './types'

const props = defineProps<{
  // Node Modal
  showNodeModal: boolean
  nodeModalMode: 'add' | 'edit'
  editingNode: ConfigNodeItem
  availableNodes: OverviewNodeItem[]

  // Group Modal
  showGroupModal: boolean
  groupModalMode: 'add' | 'edit'
  editingGroup: EditingGroupState
  nodeSearchQuery: string
  availableSubscriptions: OverviewSubItem[]
  groupCandidateNodes: OverviewNodeItem[]
  filteredAllNodes: OverviewNodeItem[]
  groupDaePreview: string

  // Route Modal
  showRouteModal: boolean
  routeModalMode: 'add' | 'edit'
  routeModalTab: 'form' | 'guide'
  routeInputMode: 'preset' | 'builder' | 'custom'
  selectedPresetId: string
  builderItems: ConditionBuilderItem[]
  editingRoute: { condition: string; target: string; customTarget: string; index: number }
  routingPresetsList: RoutingPreset[]
  routingSyntaxGuideList: SyntaxDocSection[]
  groups: ConfigGroupItem[]

  // Sub Modal
  showSubModal: boolean
  editingSub: ConfigSubItem
}>()

defineEmits<{
  (e: 'close-node'): void
  (e: 'save-node'): void

  (e: 'close-group'): void
  (e: 'save-group'): void
  (e: 'update:nodeSearchQuery', val: string): void
  (e: 'toggle-node-key', key: string): void
  (e: 'select-all-nodes'): void
  (e: 'clear-selected-nodes'): void

  (e: 'close-route'): void
  (e: 'save-route'): void
  (e: 'update:routeModalTab', val: 'form' | 'guide'): void
  (e: 'update:routeInputMode', val: 'preset' | 'builder' | 'custom'): void
  (e: 'update:selectedPresetId', val: string): void
  (e: 'apply-preset', id: string): void
  (e: 'update-builder'): void
  (e: 'add-builder-item'): void
  (e: 'remove-builder-item', idx: number): void
  (e: 'apply-example', ex: { code: string; explain: string }): void

  (e: 'close-sub'): void
  (e: 'save-sub'): void
}>()

// Chain Proxy visual builder state inside Node Modal
const nodeInputKind = ref<'url' | 'chain'>('url')
const chainHop1 = ref('')
const chainHop2 = ref('')
const chainHop3 = ref('')

function syncChainToNodeUrl() {
  const hops = [chainHop1.value, chainHop2.value, chainHop3.value].map(h => h.trim()).filter(Boolean)
  if (hops.length >= 2) {
    props.editingNode.url = hops.join(' -> ')
    props.editingNode.protocol = 'CHAIN'
  }
}

watch(
  () => props.showNodeModal,
  (open) => {
    if (!open) return
    const raw = (props.editingNode.url || '').trim()
    if (raw.includes('->')) {
      nodeInputKind.value = 'chain'
      const parts = raw.replace(/^chain:\s*/i, '').split('->').map(s => s.trim()).filter(Boolean)
      chainHop1.value = parts[0] || ''
      chainHop2.value = parts[1] || ''
      chainHop3.value = parts[2] || ''
    } else {
      nodeInputKind.value = 'url'
      chainHop1.value = props.availableNodes[0]?.key || ''
      chainHop2.value = props.availableNodes[1]?.key || ''
      chainHop3.value = ''
    }
  }
)

function switchNodeInputKind(kind: 'url' | 'chain') {
  nodeInputKind.value = kind
  if (kind === 'chain') {
    if (!chainHop1.value && props.availableNodes.length > 0) chainHop1.value = props.availableNodes[0].key
    if (!chainHop2.value && props.availableNodes.length > 1) chainHop2.value = props.availableNodes[1].key
    syncChainToNodeUrl()
  }
}

// Group composite filter helpers
function isRegionPresetActive(keywords: string[]): boolean {
  const cur = new Set(normalizeKeywordList(props.editingGroup.includeKeywordsText).map(s => s.toLowerCase()))
  return keywords.some(k => cur.has(k.toLowerCase()))
}

function toggleRegionPreset(keywords: string[]) {
  const cur = normalizeKeywordList(props.editingGroup.includeKeywordsText)
  const lowerSet = new Set(cur.map(s => s.toLowerCase()))
  const active = keywords.some(k => lowerSet.has(k.toLowerCase()))
  if (active) {
    const removeSet = new Set(keywords.map(k => k.toLowerCase()))
    props.editingGroup.includeKeywordsText = cur.filter(k => !removeSet.has(k.toLowerCase())).join(', ')
  } else {
    props.editingGroup.includeKeywordsText = normalizeKeywordList([...cur, ...keywords]).join(', ')
  }
}

function applyExcludeInfoNodes() {
  const cur = normalizeKeywordList(props.editingGroup.excludeKeywordsText)
  props.editingGroup.excludeKeywordsText = normalizeKeywordList([...cur, ...INFO_NODE_EXCLUDE_KEYWORDS]).join(', ')
}
</script>

<template>
  <!-- Node Modal -->
  <div v-if="showNodeModal" class="modal-backdrop" @click.self="$emit('close-node')">
    <div class="modal-card">
      <div class="modal-header">
        <h3>{{ nodeModalMode === 'add' ? t('config.modal_add_node') : t('config.modal_edit_node') }}</h3>
        <button class="close-btn" @click="$emit('close-node')">&times;</button>
      </div>
      <div class="modal-body form-modal">
        <div class="field">
          <label>{{ t('config.field.node_key') }}</label>
          <input v-model="editingNode.key" :disabled="nodeModalMode === 'edit'" :placeholder="t('config.field.node_key_ph')" />
        </div>

        <!-- Single URL vs Chain Proxy Toggle -->
        <div class="source-type-switcher" style="margin-bottom: 12px;">
          <button type="button" class="source-tab-btn" :class="{ active: nodeInputKind === 'url' }" @click="switchNodeInputKind('url')">
            <Server class="tab-icon" :size="14" />
            <span>{{ t('config.node_mode_single') }}</span>
          </button>
          <button type="button" class="source-tab-btn" :class="{ active: nodeInputKind === 'chain' }" @click="switchNodeInputKind('chain')">
            <Link2 class="tab-icon" :size="14" />
            <span>{{ t('config.node_mode_chain') }}</span>
          </button>
        </div>

        <div v-if="nodeInputKind === 'url'" class="field">
          <label>{{ t('config.field.node_link') }}</label>
          <textarea v-model="editingNode.url" rows="3" :placeholder="t('config.field.node_link_ph')"></textarea>
        </div>

        <div v-else class="chain-builder-box">
          <p class="chain-hint">{{ t('config.chain_desc') }}</p>
          <div class="chain-hops-grid">
            <div class="field">
              <label>{{ t('config.chain_hop1') }}</label>
              <input
                v-model="chainHop1"
                list="daex-node-keys-list"
                class="form-control mono"
                :placeholder="t('config.chain_hop_ph')"
                @input="syncChainToNodeUrl"
              />
            </div>
            <div class="field">
              <label>{{ t('config.chain_hop2') }}</label>
              <input
                v-model="chainHop2"
                list="daex-node-keys-list"
                class="form-control mono"
                :placeholder="t('config.chain_hop_ph')"
                @input="syncChainToNodeUrl"
              />
            </div>
            <div class="field">
              <label>{{ t('config.chain_hop3') }}</label>
              <input
                v-model="chainHop3"
                list="daex-node-keys-list"
                class="form-control mono"
                :placeholder="t('config.chain_hop_opt_ph')"
                @input="syncChainToNodeUrl"
              />
            </div>
          </div>
          <datalist id="daex-node-keys-list">
            <option v-for="n in availableNodes" :key="n.key" :value="n.key">{{ n.flag }} {{ n.name }}</option>
          </datalist>
          <div class="chain-preview-strip mono">
            <span class="chain-hop-pill">{{ chainHop1 || '?' }}</span>
            <ArrowRight :size="13" />
            <span class="chain-hop-pill">{{ chainHop2 || '?' }}</span>
            <template v-if="chainHop3">
              <ArrowRight :size="13" />
              <span class="chain-hop-pill">{{ chainHop3 }}</span>
            </template>
          </div>
          <div class="field" style="margin-top: 8px;">
            <label>{{ t('config.chain_raw_expr') }}</label>
            <input v-model="editingNode.url" class="form-control mono" placeholder="entry_node -> exit_node" />
          </div>
        </div>

        <div class="modal-actions">
          <button class="btn btn-secondary" @click="$emit('close-node')">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" @click="$emit('save-node')">{{ t('common.save') }}</button>
        </div>
      </div>
    </div>
  </div>

  <!-- Group Modal -->
  <div v-if="showGroupModal" class="modal-backdrop" @click.self="$emit('close-group')">
    <div class="modal-card modal-lg group-editor-modal">
      <div class="modal-header">
        <div class="modal-title-wrap">
          <Layers class="modal-title-icon" :size="20" />
          <div>
            <h3>{{ groupModalMode === 'add' ? '新增出站策略分组' : `编辑策略分组: ${editingGroup.name}` }}</h3>
            <span class="modal-subtitle">选择订阅源或节点联动范围，并按需自动生成 fixed(N) 固定节点绑定代码</span>
          </div>
        </div>
        <button class="close-btn" @click="$emit('close-group')">&times;</button>
      </div>

      <div class="modal-body form-modal group-modal-body">
        <!-- Step 1 -->
        <div class="form-step-card">
          <div class="step-card-header">
            <span class="step-badge">1</span>
            <h4>分组基本标识</h4>
          </div>
          <div class="field mb-2">
            <label>{{ t('config.field.group_name') }} <span class="text-danger">*</span></label>
            <input
              v-model="editingGroup.name"
              :disabled="groupModalMode === 'edit'"
              :placeholder="t('config.field.group_name_ph')"
              class="form-control"
            />
          </div>
          <div v-if="groupModalMode === 'add'" class="quick-names-row">
            <span class="quick-names-lbl">{{ t('config.group.quick_names') }}:</span>
            <button
              v-for="qn in ['proxy', 'streaming', 'japan', 'game', 'backup', 'auto']"
              :key="qn"
              type="button"
              class="quick-name-btn"
              :class="{ active: editingGroup.name === qn }"
              @click="editingGroup.name = qn"
            >
              {{ qn }}
            </button>
          </div>
        </div>

        <!-- Step 2 -->
        <div class="form-step-card">
          <div class="step-card-header">
            <span class="step-badge">2</span>
            <h4>{{ t('config.group.step1_title') }}</h4>
          </div>

          <div class="source-type-switcher">
            <button type="button" class="source-tab-btn" :class="{ active: editingGroup.sourceType === 'sub' }" @click="editingGroup.sourceType = 'sub'">
              <Radio class="tab-icon" :size="14" />
              <span>{{ t('config.group.source_sub') }}</span>
            </button>
            <button type="button" class="source-tab-btn" :class="{ active: editingGroup.sourceType === 'nodes' }" @click="editingGroup.sourceType = 'nodes'">
              <Server class="tab-icon" :size="14" />
              <span>{{ t('config.group.source_nodes') }}</span>
            </button>
            <button type="button" class="source-tab-btn" :class="{ active: editingGroup.sourceType === 'custom' }" @click="editingGroup.sourceType = 'custom'">
              <Code class="tab-icon" :size="14" />
              <span>{{ t('config.group.source_custom') }}</span>
            </button>
          </div>

          <div v-if="editingGroup.sourceType === 'sub'" class="source-content-box">
            <div v-if="availableSubscriptions.length === 0" class="empty-hint-box">
              <AlertCircle :size="16" class="text-amber" />
              <span>{{ t('config.group.no_subs') }}</span>
            </div>
            <div v-else class="field">
              <label>{{ t('config.group.select_sub') }}:</label>
              <select v-model="editingGroup.selectedSubTag" class="form-control">
                <option value="">{{ t('config.group.all_subs_opt') }}</option>
                <option v-for="s in availableSubscriptions" :key="s.tag" :value="s.tag">
                  📡 {{ s.tag }} ({{ s.nodeCount > 0 ? `共 ${s.nodeCount} 个节点` : '订阅源' }})
                </option>
              </select>

              <!-- Composite Keyword Filter Builder -->
              <div class="composite-filter-box">
                <div class="region-chips-row">
                  <span class="quick-names-lbl">{{ t('config.group.region_quick') }}:</span>
                  <button
                    v-for="rp in REGION_FILTER_PRESETS"
                    :key="rp.id"
                    type="button"
                    class="quick-name-btn"
                    :class="{ active: isRegionPresetActive(rp.keywords) }"
                    @click="toggleRegionPreset(rp.keywords)"
                  >
                    {{ rp.label }}
                  </button>
                </div>

                <div class="composite-inputs-grid">
                  <div class="field">
                    <label>{{ t('config.group.include_kw_label') }}</label>
                    <input
                      v-model="editingGroup.includeKeywordsText"
                      class="form-control"
                      :placeholder="t('config.group.include_kw_ph')"
                    />
                  </div>
                  <div class="field">
                    <div class="label-with-action">
                      <label>{{ t('config.group.exclude_kw_label') }}</label>
                      <button type="button" class="btn-text-xs" @click="applyExcludeInfoNodes">
                        <Sparkles :size="11" /> {{ t('config.group.exclude_info_preset') }}
                      </button>
                    </div>
                    <input
                      v-model="editingGroup.excludeKeywordsText"
                      class="form-control"
                      :placeholder="t('config.group.exclude_kw_ph')"
                    />
                  </div>
                </div>
              </div>
            </div>
          </div>

          <div v-else-if="editingGroup.sourceType === 'nodes'" class="source-content-box">
            <div class="nodes-select-toolbar">
              <div class="search-input-wrap">
                <Search :size="14" class="search-icon" />
                <input
                  :value="nodeSearchQuery"
                  @input="$emit('update:nodeSearchQuery', ($event.target as HTMLInputElement).value)"
                  class="search-mini"
                  placeholder="搜索节点名称 / 协议 / IP..."
                />
              </div>
              <div class="nodes-select-actions">
                <button type="button" class="btn-xs" @click="$emit('select-all-nodes')">全选匹配</button>
                <button type="button" class="btn-xs" @click="$emit('clear-selected-nodes')">清空</button>
                <span class="selected-count-badge">已选 {{ editingGroup.selectedNodeKeys.length }} 个节点</span>
              </div>
            </div>

            <div class="nodes-checkbox-list">
              <label
                v-for="n in filteredAllNodes"
                :key="n.key"
                class="node-check-item"
                :class="{ selected: editingGroup.selectedNodeKeys.includes(n.key) }"
              >
                <input
                  type="checkbox"
                  :checked="editingGroup.selectedNodeKeys.includes(n.key)"
                  @change="$emit('toggle-node-key', n.key)"
                />
                <span class="node-flag">{{ n.flag || '🛡️' }}</span>
                <span class="node-name truncate">{{ n.name || n.key }}</span>
                <span class="node-proto-badge">{{ n.protocol }}</span>
                <span class="node-addr truncate">{{ n.address }}:{{ n.port }}</span>
              </label>
            </div>
          </div>

          <div v-else class="source-content-box">
            <label>{{ t('config.field.group_filters') }}</label>
            <textarea
              v-model="editingGroup.customFilterText"
              rows="3"
              class="form-control mono"
              :placeholder="t('config.field.group_filters_ph')"
            ></textarea>
          </div>

          <!-- Live Matched Nodes Preview (for all filter modes) -->
          <div class="live-match-preview">
            <div class="live-match-head">
              <span class="stat-pill" :class="{ warn: groupCandidateNodes.length === 0 }">
                {{ t('config.group.live_match_count', { matched: groupCandidateNodes.length, total: availableNodes.length }) }}
              </span>
              <span v-if="groupCandidateNodes.length === 0" class="t-warn t-small">
                {{ t('config.group.live_match_empty') }}
              </span>
            </div>
            <div v-if="groupCandidateNodes.length > 0" class="live-match-chips">
              <span v-for="n in groupCandidateNodes.slice(0, 14)" :key="n.key" class="match-node-chip">
                <span>{{ n.flag || '🌐' }}</span>
                <span class="truncate">{{ n.name || n.key }}</span>
              </span>
              <span v-if="groupCandidateNodes.length > 14" class="match-node-chip more">
                +{{ groupCandidateNodes.length - 14 }}
              </span>
            </div>
          </div>
        </div>

        <!-- Step 3 -->
        <div class="form-step-card">
          <div class="step-card-header">
            <span class="step-badge">3</span>
            <h4>{{ t('config.group.step2_title') }}</h4>
          </div>

          <div class="policy-modes-grid">
            <label class="policy-mode-card" :class="{ active: editingGroup.policyMode === 'min_moving_avg' }">
              <input type="radio" value="min_moving_avg" v-model="editingGroup.policyMode" />
              <div class="mode-info">
                <strong class="mode-title">min_moving_avg</strong>
                <span class="mode-desc">最小移动平均延迟 (推荐, 动态防抖最佳选路)</span>
              </div>
            </label>
            <label class="policy-mode-card" :class="{ active: editingGroup.policyMode === 'min_avg10' }">
              <input type="radio" value="min_avg10" v-model="editingGroup.policyMode" />
              <div class="mode-info">
                <strong class="mode-title">min_avg10</strong>
                <span class="mode-desc">最近 10 次平均延迟最小</span>
              </div>
            </label>
            <label class="policy-mode-card" :class="{ active: editingGroup.policyMode === 'min' }">
              <input type="radio" value="min" v-model="editingGroup.policyMode" />
              <div class="mode-info">
                <strong class="mode-title">min</strong>
                <span class="mode-desc">绝对最低瞬时延迟</span>
              </div>
            </label>
            <label class="policy-mode-card" :class="{ active: editingGroup.policyMode === 'random' }">
              <input type="radio" value="random" v-model="editingGroup.policyMode" />
              <div class="mode-info">
                <strong class="mode-title">random</strong>
                <span class="mode-desc">随机均衡调度节点</span>
              </div>
            </label>
            <label class="policy-mode-card highlight-fixed" :class="{ active: editingGroup.policyMode === 'fixed' }">
              <input type="radio" value="fixed" v-model="editingGroup.policyMode" />
              <div class="mode-info">
                <strong class="mode-title">fixed(N) 固定节点模式 🎯</strong>
                <span class="mode-desc">选择固定某个节点，自动生成数字序号代码</span>
              </div>
            </label>
          </div>

          <div v-if="editingGroup.policyMode === 'fixed'" class="fixed-node-picker-box">
            <div class="picker-header">
              <Crosshair :size="16" class="text-primary" />
              <strong>{{ t('config.group.step3_title') }}</strong>
              <span class="text-muted">(点击下方候选节点，自动生成数字序号代码)</span>
            </div>

            <div v-if="groupCandidateNodes.length === 0" class="no-candidate-warn">
              <AlertCircle :size="16" class="text-amber" />
              <span>当前节点来源暂无候选节点，请检查上方节点来源设置</span>
            </div>

            <div v-else class="candidate-nodes-list">
              <div
                v-for="(node, idx) in groupCandidateNodes"
                :key="node.key"
                class="candidate-node-row"
                :class="{ active: editingGroup.fixedNodeIndex === idx }"
                @click="editingGroup.fixedNodeIndex = idx"
              >
                <div class="row-left">
                  <span class="index-badge">[{{ idx }}]</span>
                  <span class="flag-icon">{{ node.flag || '🛡️' }}</span>
                  <strong class="node-name truncate">{{ node.name || node.key }}</strong>
                  <span class="proto-tag">{{ node.protocol }}</span>
                </div>
                <div class="row-right">
                  <span class="node-addr truncate">{{ node.address }}:{{ node.port }}</span>
                  <span v-if="node.latency" class="latency-pill">{{ node.latency }}ms</span>
                  <span v-if="editingGroup.fixedNodeIndex === idx" class="bound-tag">✓ 已绑定 [{{ idx }}]</span>
                </div>
              </div>
            </div>

            <div class="fixed-code-banner">
              <Zap :size="16" class="banner-icon" />
              <div class="banner-content">
                <strong>{{ t('config.group.fixed_hint', { code: `fixed(${editingGroup.fixedNodeIndex})`, index: editingGroup.fixedNodeIndex, name: groupCandidateNodes[editingGroup.fixedNodeIndex]?.name || groupCandidateNodes[editingGroup.fixedNodeIndex]?.key || '节点' }) }}</strong>
              </div>
            </div>
          </div>
        </div>

        <!-- Step 4 -->
        <div class="form-step-card preview-card">
          <div class="step-card-header">
            <Code class="step-icon" :size="15" />
            <h4>{{ t('config.group.preview_title') }}</h4>
          </div>
          <pre class="dae-preview-code mono">{{ groupDaePreview }}</pre>
        </div>

        <div class="modal-actions">
          <button class="btn btn-secondary" @click="$emit('close-group')">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" @click="$emit('save-group')">{{ t('common.save') }}</button>
        </div>
      </div>
    </div>
  </div>

  <!-- Route Rule Modal -->
  <div v-if="showRouteModal" class="modal-backdrop" @click.self="$emit('close-route')">
    <div class="modal-card modal-lg">
      <div class="modal-header">
        <div class="modal-title-with-tabs">
          <h3>{{ routeModalMode === 'add' ? t('routing.editor_title_add') : t('routing.editor_title_edit') }}</h3>
          <div class="modal-subtabs">
            <button class="subtab-btn" :class="{ active: routeModalTab === 'form' }" @click="$emit('update:routeModalTab', 'form')">
              <Sliders :size="13" />
              <span>{{ t('config.route_tab_config') }}</span>
            </button>
            <button class="subtab-btn" :class="{ active: routeModalTab === 'guide' }" @click="$emit('update:routeModalTab', 'guide')">
              <BookOpen :size="13" />
              <span>{{ t('config.route_tab_guide') }}</span>
            </button>
          </div>
        </div>
        <button class="close-btn" @click="$emit('close-route')">&times;</button>
      </div>

      <div v-if="routeModalTab === 'form'" class="modal-body form-modal">
        <div class="route-input-tabs">
          <button class="tab-pill" :class="{ active: routeInputMode === 'preset' }" @click="$emit('update:routeInputMode', 'preset')">
            <Sparkles :size="12" /> {{ t('routing.editor_mode_preset') }}
          </button>
          <button class="tab-pill" :class="{ active: routeInputMode === 'builder' }" @click="$emit('update:routeInputMode', 'builder')">
            <Sliders :size="12" /> {{ t('routing.editor_mode_builder') }}
          </button>
          <button class="tab-pill" :class="{ active: routeInputMode === 'custom' }" @click="$emit('update:routeInputMode', 'custom')">
            <FileCode :size="12" /> {{ t('routing.editor_mode_custom') }}
          </button>
        </div>

        <div v-if="routeInputMode === 'preset'" class="preset-section">
          <div class="field">
            <label>{{ t('routing.select_preset_label') }}</label>
            <select
              :value="selectedPresetId"
              @change="
                $emit('update:selectedPresetId', ($event.target as HTMLSelectElement).value);
                $emit('apply-preset', ($event.target as HTMLSelectElement).value)
              "
            >
              <option v-for="p in routingPresetsList" :key="p.id" :value="p.id">
                {{ p.name }} ({{ p.description }})
              </option>
            </select>
            <div class="preset-tip-box" v-if="routingPresetsList.find(x => x.id === selectedPresetId)?.tip">
              <Info :size="13" />
              <span>{{ routingPresetsList.find(x => x.id === selectedPresetId)?.tip }}</span>
            </div>
          </div>
        </div>

        <div v-else-if="routeInputMode === 'builder'" class="builder-section">
          <div class="builder-items-list">
            <div v-for="(item, bIdx) in builderItems" :key="bIdx" class="builder-row">
              <label class="builder-not-check" :title="t('routing.builder_not')">
                <input type="checkbox" v-model="item.not" @change="$emit('update-builder')" />
                <span>{{ t('routing.builder_not') }}</span>
              </label>

              <select v-model="item.type" class="builder-type-select" @change="$emit('update-builder')">
                <option value="domain">{{ t('routing.type_domain') }}</option>
                <option value="dip">{{ t('routing.type_dip') }}</option>
                <option value="dport">{{ t('routing.type_dport') }}</option>
                <option value="sip">{{ t('routing.type_sip') }}</option>
                <option value="sport">{{ t('routing.type_sport') }}</option>
                <option value="l4proto">{{ t('routing.type_l4proto') }}</option>
                <option value="ipversion">{{ t('routing.type_ipver_opt') }}</option>
                <option value="pname">{{ t('routing.type_pname') }}</option>
                <option value="mac">{{ t('routing.type_mac') }}</option>
              </select>

              <select v-if="item.type === 'domain'" v-model="item.modifier" class="builder-mod-select" @change="$emit('update-builder')">
                <option value="geosite">{{ t('routing.sub_geosite_opt') }}</option>
                <option value="suffix">{{ t('routing.sub_suffix_opt') }}</option>
                <option value="keyword">{{ t('routing.sub_keyword_opt') }}</option>
                <option value="full">{{ t('routing.sub_full_opt') }}</option>
                <option value="regex">{{ t('routing.sub_regex_opt') }}</option>
                <option value="none">{{ t('routing.sub_domain_default_opt') }}</option>
              </select>

              <select v-else-if="item.type === 'dip'" v-model="item.modifier" class="builder-mod-select" @change="$emit('update-builder')">
                <option value="geoip">{{ t('routing.sub_geoip_opt') }}</option>
                <option value="none">{{ t('routing.sub_ip_cidr_opt') }}</option>
              </select>

              <div class="builder-val-box">
                <input
                  type="text"
                  v-model="item.value"
                  @input="$emit('update-builder')"
                  :placeholder="
                    item.type === 'domain' ? (item.modifier === 'geosite' ? t('routing.ph_domain_geosite') : t('routing.ph_domain_suffix')) :
                    item.type === 'dip' ? (item.modifier === 'geoip' ? t('routing.ph_dip_geoip') : t('routing.ph_dip_cidr')) :
                    item.type === 'dport' ? t('routing.ph_dport') :
                    item.type === 'sip' ? t('routing.ph_sip') :
                    item.type === 'pname' ? t('routing.ph_pname') :
                    item.type === 'mac' ? t('routing.ph_mac') : '...'
                  "
                  class="builder-val-input"
                />
                <div class="quick-chips">
                  <template v-if="item.type === 'domain' && item.modifier === 'geosite'">
                    <span class="chip" @click="item.value = 'cn'; $emit('update-builder')">cn</span>
                    <span class="chip" @click="item.value = 'google'; $emit('update-builder')">google</span>
                    <span class="chip" @click="item.value = 'category-ads-all'; $emit('update-builder')">ads-all</span>
                    <span class="chip" @click="item.value = 'github'; $emit('update-builder')">github</span>
                  </template>
                  <template v-else-if="item.type === 'dip' && item.modifier === 'geoip'">
                    <span class="chip" @click="item.value = 'private'; $emit('update-builder')">private</span>
                    <span class="chip" @click="item.value = 'cn'; $emit('update-builder')">cn</span>
                    <span class="chip" @click="item.value = 'us'; $emit('update-builder')">us</span>
                  </template>
                  <template v-else-if="item.type === 'dport'">
                    <span class="chip" @click="item.value = '80, 443'; $emit('update-builder')">80, 443</span>
                    <span class="chip" @click="item.value = '53'; $emit('update-builder')">53 (DNS)</span>
                    <span class="chip" @click="item.value = '22'; $emit('update-builder')">22 (SSH)</span>
                  </template>
                </div>
              </div>

              <button
                type="button"
                class="btn-icon delete"
                :disabled="builderItems.length <= 1"
                @click="$emit('remove-builder-item', bIdx)"
                :title="t('routing.btn_del_condition')"
              >
                <Trash2 :size="13" />
              </button>
            </div>

            <button type="button" class="btn btn-secondary btn-sm btn-add-cond" @click="$emit('add-builder-item')">
              <Plus :size="12" /> {{ t('routing.builder_btn_add_and') }}
            </button>
          </div>
        </div>

        <div v-else class="custom-section">
          <div class="field">
            <label>{{ t('routing.custom_expr_label') }}</label>
            <input v-model="editingRoute.condition" :placeholder="t('routing.custom_expr_ph')" class="mono-input" />
            <span class="help-text">{{ t('routing.custom_expr_hint') }}</span>
          </div>
        </div>

        <div class="syntax-preview-box">
          <span class="preview-label">{{ t('routing.stmt_title') }}:</span>
          <code class="preview-code">
            {{ editingRoute.condition.trim() === 'fallback' ? `fallback: ${editingRoute.target === '__custom__' ? (editingRoute.customTarget || '[target]') : editingRoute.target}` : `${editingRoute.condition || '[condition]'} -> ${editingRoute.target === '__custom__' ? (editingRoute.customTarget || '[target]') : editingRoute.target}` }}
          </code>
        </div>

        <div class="field">
          <label>{{ t('routing.target_action_label') }}</label>
          <select v-model="editingRoute.target" class="target-select">
            <optgroup :label="t('routing.optgroup_builtin')">
              <option value="direct">{{ t('routing.target_opt_direct') }}</option>
              <option value="must_direct">{{ t('routing.target_opt_must_direct') }}</option>
              <option value="block">{{ t('routing.target_opt_block') }}</option>
            </optgroup>
            <optgroup :label="t('routing.optgroup_groups')">
              <option v-for="g in groups" :key="g.name" :value="g.name">
                {{ g.name }} ({{ t('routing.group_policy_prefix') }}: {{ g.policy }})
              </option>
            </optgroup>
            <optgroup :label="t('routing.optgroup_advanced')">
              <option value="__custom__">{{ t('routing.target_opt_custom') }}</option>
            </optgroup>
          </select>
        </div>

        <div v-if="editingRoute.target === '__custom__'" class="field">
          <label>{{ t('routing.custom_target_label') }}</label>
          <input v-model="editingRoute.customTarget" :placeholder="t('routing.custom_target_ph')" />
        </div>

        <div class="modal-actions">
          <button class="btn btn-secondary" @click="$emit('close-route')">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" @click="$emit('save-route')">{{ t('routing.btn_save_rule') }}</button>
        </div>
      </div>

      <div v-else class="modal-body guide-modal">
        <div class="guide-banner">
          <div class="banner-title"><BookOpen :size="15" /> {{ t('routing.guide_title') }}</div>
          <p>{{ t('routing.guide_desc') }}</p>
        </div>

        <div class="syntax-docs-grid">
          <div v-for="(sec, sIdx) in routingSyntaxGuideList" :key="sIdx" class="syntax-card">
            <div class="syntax-card-head">
              <h4>{{ sec.title }}</h4>
              <code class="syntax-tag">{{ sec.syntax }}</code>
            </div>
            <p class="syntax-summary">{{ sec.summary }}</p>
            <div class="syntax-examples-wrap">
              <span class="ex-lbl">{{ t('routing.fast_tags_hint') }}:</span>
              <div v-for="(ex, eIdx) in sec.examples" :key="eIdx" class="syntax-example-row">
                <code class="ex-code">{{ ex.code }}</code>
                <span class="ex-explain">{{ ex.explain }}</span>
                <button class="btn-text-xs" @click="$emit('apply-example', ex)" :title="t('routing.guide_apply_tip')">
                  <Copy :size="10" /> {{ t('routing.guide_btn_apply') }}
                </button>
              </div>
            </div>
          </div>
        </div>

        <div class="modal-actions">
          <button class="btn btn-primary" @click="$emit('update:routeModalTab', 'form')">{{ t('common.back') }}</button>
        </div>
      </div>
    </div>
  </div>

  <!-- Subscription Modal -->
  <div v-if="showSubModal" class="modal-backdrop" @click.self="$emit('close-sub')">
    <div class="modal-card">
      <div class="modal-header">
        <h3>{{ t('config.new_sub') }}</h3>
        <button class="close-btn" @click="$emit('close-sub')">&times;</button>
      </div>
      <div class="modal-body form-modal">
        <div class="field">
          <label>{{ t('config.field.sub_tag') }}</label>
          <input v-model="editingSub.tag" :placeholder="t('config.field.sub_tag_ph')" />
        </div>
        <div class="field">
          <label>{{ t('config.field.sub_url') }}</label>
          <input v-model="editingSub.url" :placeholder="t('config.field.sub_url_ph')" />
        </div>
        <div class="modal-actions">
          <button class="btn btn-secondary" @click="$emit('close-sub')">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" @click="$emit('save-sub')">{{ t('common.save') }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.chain-builder-box {
  background: var(--bg-inset);
  border: 1px solid var(--border);
  border-radius: var(--r-md);
  padding: 12px;
  margin-bottom: 12px;
}
.chain-hint {
  margin: 0 0 10px 0;
  font-size: var(--fs-sm);
  color: var(--text-2);
}
.chain-hops-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
  gap: 8px;
}
.chain-preview-strip {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
  padding: 8px 10px;
  background: var(--bg-surface);
  border: 1px solid var(--border);
  border-radius: var(--r-sm);
  font-size: var(--fs-xs);
  color: var(--text-1);
}
.chain-hop-pill {
  padding: 2px 8px;
  border-radius: var(--r-sm);
  background: var(--accent-soft);
  color: var(--accent);
}
.composite-filter-box {
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px dashed var(--border);
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.region-chips-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}
.composite-inputs-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
  gap: 10px;
}
.label-with-action {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.live-match-preview {
  margin-top: 10px;
  padding: 10px 12px;
  background: var(--bg-inset);
  border: 1px solid var(--border);
  border-radius: var(--r-md);
}
.live-match-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
}
.live-match-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
}
.match-node-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 180px;
  padding: 2px 8px;
  border-radius: var(--r-sm);
  border: 1px solid var(--border);
  background: var(--bg-surface);
  font-size: var(--fs-xs);
  color: var(--text-2);
}
.match-node-chip.more {
  color: var(--accent);
  border-color: var(--accent-border);
  background: var(--accent-soft);
}
</style>
