<!--
  HelpCenter 帮助中心：按账号分组动态展示可用模型与调用示例
  Help center: available models and usage examples generated from the account group.
  版本: v0.0.29
  日期: 2026-12-05
  作者: Codex
-->
<template>
  <div class="help-page">
    <div class="page-header">
      <div>
        <h1>{{ $t('helpPage.title') }}</h1>
        <p>{{ $t('helpPage.subtitle') }}</p>
      </div>
      <a-button :loading="loading" @click="loadModels">{{ $t('helpPage.refresh') }}</a-button>
    </div>

    <a-spin :loading="loading" style="width: 100%">
      <a-tabs v-model:active-key="activeTab" class="help-tabs" type="line">
        <a-tab-pane key="quickstart" :title="$t('helpPage.tabQuickstart')">
          <div class="base-url-row">
            <span class="row-label">{{ $t('helpPage.baseUrl') }}</span>
            <code class="inline-code">{{ baseUrl }}/v1</code>
            <a-button size="mini" @click="copyText(`${baseUrl}/v1`)">{{ $t('helpPage.copy') }}</a-button>
            <span class="row-hint">{{ $t('helpPage.baseUrlHint') }}</span>
          </div>

          <div class="step-grid">
            <div class="step-card">
              <span class="step-no">1</span>
              <h3>{{ $t('helpPage.step1Title') }}</h3>
              <p>{{ $t('helpPage.step1Desc') }}</p>
              <a-button size="small" type="primary" @click="router.push('/token')">{{ $t('helpPage.step1Action') }}</a-button>
            </div>
            <div class="step-card">
              <span class="step-no">2</span>
              <h3>{{ $t('helpPage.step2Title') }}</h3>
              <p>{{ $t('helpPage.step2Desc') }}</p>
            </div>
            <div class="step-card">
              <span class="step-no">3</span>
              <h3>{{ $t('helpPage.step3Title') }}</h3>
              <p>{{ $t('helpPage.step3Desc') }}</p>
            </div>
          </div>

          <div class="code-card">
            <div class="code-head">
              <span>{{ quickstartModel }}</span>
              <a-button size="mini" type="text" @click="copyText(quickstartCode)">
                <template #icon><icon-copy /></template>
                {{ $t('helpPage.copy') }}
              </a-button>
            </div>
            <pre class="code-block"><code>{{ quickstartCode }}</code></pre>
            <div class="code-note">{{ $t('helpPage.quickstartNote') }}</div>
          </div>
        </a-tab-pane>

        <a-tab-pane key="models" :title="$t('helpPage.tabModels')">
          <div class="toolbar">
            <a-input-search v-model="keyword" :placeholder="$t('helpPage.searchPlaceholder')" allow-clear class="model-search" />
            <a-radio-group v-model="activeCategory" type="button" size="small" class="category-filter">
              <a-radio value="all">{{ $t('helpPage.all') }} {{ filteredModels.length }}</a-radio>
              <a-radio v-for="group in modelGroups" :key="group.key" :value="group.key">{{ group.label }} {{ group.items.length }}</a-radio>
            </a-radio-group>
            <span class="count">{{ $t('helpPage.modelsHint', { n: models.length }) }}</span>
          </div>

          <a-empty v-if="!filteredModels.length" :description="$t('helpPage.empty')" />

          <section v-for="group in visibleGroups" :key="group.key" class="model-group">
            <h3 class="group-title">
              <a-tag :color="group.color" size="small">{{ group.label }}</a-tag>
              <span class="count">{{ group.items.length }}</span>
            </h3>
            <div class="model-grid">
              <div v-for="model in group.items" :key="model.model_name" class="model-card">
                <div class="model-title">{{ model.display_name || model.model_name }}</div>
                <div v-if="model.display_name" class="model-id">{{ model.model_name }}</div>
                <div class="model-tags">
                  <a-tag v-for="modality in model.capabilities?.input_modalities || []" :key="`in-${modality}`" size="small" color="blue">
                    {{ $t('helpPage.inputTag', { name: modality }) }}
                  </a-tag>
                  <a-tag v-for="modality in model.capabilities?.output_modalities || []" :key="`out-${modality}`" size="small" color="green">
                    {{ $t('helpPage.outputTag', { name: modality }) }}
                  </a-tag>
                </div>
                <div class="model-ops">
                  <a-tag v-for="operation in operationsOf(model)" :key="operation" size="small" color="arcoblue">
                    {{ modelOperationLabel(operation, locale) }}
                  </a-tag>
                  <span v-if="!operationsOf(model).length" class="model-id">{{ $t('helpPage.noExampleOps') }}</span>
                </div>
                <a-button v-if="operationsOf(model).length" size="small" type="outline" @click="openExample(model)">
                  {{ $t('helpPage.viewExample') }}
                </a-button>
              </div>
            </div>
          </section>
        </a-tab-pane>

        <a-tab-pane key="endpoints" :title="$t('helpPage.tabEndpoints')">
          <a-table row-key="operation" :columns="endpointColumns" :data="endpointRows" :pagination="false" size="small" :scroll="{ x: 900 }">
            <template #endpoint="{ record }"><code class="inline-code">{{ record.path }}</code></template>
          </a-table>
        </a-tab-pane>

        <a-tab-pane key="faq" :title="$t('helpPage.tabFaq')">
          <a-collapse :bordered="false" :default-active-key="['faq1']">
            <a-collapse-item v-for="item in faqItems" :key="item.key" :header="item.question">
              <p class="faq-answer">{{ item.answer }}</p>
            </a-collapse-item>
          </a-collapse>
        </a-tab-pane>
      </a-tabs>
    </a-spin>

    <a-modal
      :visible="!!exampleModel"
      :title="$t('helpPage.exampleTitle', { model: exampleModel?.model_name || '' })"
      :footer="false"
      width="min(780px, calc(100vw - 32px))"
      @cancel="closeExample"
    >
      <div v-if="exampleModel" class="example-body">
        <div class="example-toolbar">
          <a-select v-model="exampleOperation" :aria-label="$t('helpPage.operation')" style="min-width: 200px">
            <a-option v-for="operation in exampleOperations" :key="operation" :value="operation">
              {{ modelOperationLabel(operation, locale) }}
            </a-option>
          </a-select>
          <a-radio-group v-model="exampleLanguage" type="button" size="small">
            <a-radio v-for="item in EXAMPLE_LANGUAGES" :key="item.value" :value="item.value">{{ item.label }}</a-radio>
          </a-radio-group>
          <a-button size="mini" type="text" :disabled="!exampleCode" @click="copyText(exampleCode)">
            <template #icon><icon-copy /></template>
            {{ $t('helpPage.copy') }}
          </a-button>
        </div>
        <a-alert v-if="!exampleCode" type="warning">{{ $t('helpPage.noExample') }}</a-alert>
        <pre v-else class="code-block"><code>{{ exampleCode }}</code></pre>
      </div>
    </a-modal>
  </div>
</template>

<script setup>
import { ref, computed, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { Message } from '@arco-design/web-vue'
import { IconCopy } from '@arco-design/web-vue/es/icon'
import api from '@/api'
import { useStatusStore } from '@/stores/status'
import { groupModelsByCategory, modelOperationLabel } from '@/utils/modelCategory'
import { buildModelExample } from '@/utils/modelExamples'
import { HELP_OPERATIONS, filterHelpModels, helpModelOperations } from '@/utils/modelHelp'

const EXAMPLE_LANGUAGES = [
  { value: 'curl', label: 'curl' },
  { value: 'python', label: 'Python (OpenAI SDK)' },
  { value: 'node', label: 'Node.js (OpenAI SDK)' },
]

const router = useRouter()
const { t, locale } = useI18n()
const statusStore = useStatusStore()

const models = ref([])
const loading = ref(false)
const activeTab = ref('quickstart')
const keyword = ref('')
const activeCategory = ref('all')
const exampleModel = ref(null)
const exampleOperation = ref('')
const exampleLanguage = ref('curl')

const baseUrl = computed(() => {
  const configured = (statusStore.status?.server_address || '').replace(/\/+$/, '')
  // 未配置服务器地址、或仍是内置默认值时，自动使用当前访问域名。
  // Fall back to the current origin when the server address is unset or still the default.
  if (!configured || configured === 'http://localhost:3000') {
    const origin = typeof window !== 'undefined' ? window.location.origin : ''
    return origin.replace(/\/+$/, '')
  }
  return configured
})

const filteredModels = computed(() => filterHelpModels(models.value, keyword.value))
const modelGroups = computed(() => groupModelsByCategory(filteredModels.value, undefined, locale.value))
const visibleGroups = computed(() => (activeCategory.value === 'all'
  ? modelGroups.value
  : modelGroups.value.filter(group => group.key === activeCategory.value)))

// 搜索导致当前分类不再有结果时，回到「全部」，避免出现空列表。
// Reset to All when the active category disappears after filtering.
watch(modelGroups, groups => {
  if (activeCategory.value !== 'all' && !groups.some(group => group.key === activeCategory.value)) {
    activeCategory.value = 'all'
  }
})

const quickstartModel = computed(() => models.value
  .find(model => helpModelOperations(model).includes('chat.generate'))?.model_name || 'your-model')
const quickstartCode = computed(() => buildModelExample({
  model: quickstartModel.value,
  operation: 'chat.generate',
  language: 'curl',
  baseUrl: baseUrl.value,
  apiKey: 'sk-your-token',
}).code)

const exampleOperations = computed(() => (exampleModel.value ? helpModelOperations(exampleModel.value) : []))
const exampleCode = computed(() => {
  if (!exampleModel.value || !exampleOperation.value) return ''
  return buildModelExample({
    model: exampleModel.value.model_name,
    operation: exampleOperation.value,
    language: exampleLanguage.value,
    baseUrl: baseUrl.value,
    apiKey: 'sk-your-token',
  }).code
})

// 各模型可用的调用能力预计算一次，避免卡片重复解析能力声明。
// Precompute callable operations once instead of re-parsing per card render.
const operationsByModel = computed(() => {
  const map = {}
  for (const model of models.value) map[model.model_name] = helpModelOperations(model)
  return map
})

const endpointColumns = computed(() => [
  { title: t('helpPage.colOperation'), dataIndex: 'operation', width: 140 },
  { title: t('helpPage.colMethod'), dataIndex: 'method', width: 80 },
  { title: t('helpPage.colEndpoint'), slotName: 'endpoint', width: 220 },
  { title: t('helpPage.colFields'), dataIndex: 'fields' },
  { title: t('helpPage.colNote'), dataIndex: 'note' },
])
const endpointRows = computed(() => HELP_OPERATIONS.map(item => ({
  operation: modelOperationLabel(item.operation, locale.value),
  path: item.path,
  method: item.method,
  fields: item.fields.join(' · '),
  note: t(`helpPage.opNotes.${item.operation.replace('.', '_')}`),
})))

const faqItems = computed(() => [1, 2, 3, 4].map(index => ({
  key: `faq${index}`,
  question: t(`helpPage.faq${index}Q`),
  answer: t(`helpPage.faq${index}A`),
})))

function operationsOf(model) {
  return operationsByModel.value[model.model_name] || []
}

function openExample(model) {
  exampleModel.value = model
  exampleOperation.value = operationsOf(model)[0] || ''
  exampleLanguage.value = 'curl'
}

function closeExample() {
  exampleModel.value = null
  exampleOperation.value = ''
}

async function loadModels() {
  loading.value = true
  try {
    const { data } = await api.get('/api/model/options')
    if (data.success) models.value = Array.isArray(data.data) ? data.data : []
    else Message.error(data.message || t('helpPage.empty'))
  } catch (error) {
    Message.error(error.response?.data?.message || error.message || t('helpPage.empty'))
  } finally {
    loading.value = false
  }
}

async function copyText(text) {
  if (!text) return
  try {
    if (window.isSecureContext && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
    } else {
      const textarea = document.createElement('textarea')
      textarea.value = text
      textarea.setAttribute('readonly', '')
      textarea.style.position = 'fixed'
      textarea.style.opacity = '0'
      document.body.appendChild(textarea)
      try {
        textarea.select()
        if (!document.execCommand('copy')) throw new Error('copy failed')
      } finally {
        document.body.removeChild(textarea)
      }
    }
    Message.success(t('helpPage.copied'))
  } catch {
    Message.error(t('helpPage.copyFailed'))
  }
}

onMounted(() => {
  if (!statusStore.loaded) statusStore.fetchStatus()
  loadModels()
})
</script>

<style scoped>
.help-page { padding: 24px; }
.page-header { display: flex; align-items: flex-start; justify-content: space-between; gap: 24px; margin-bottom: 20px; }
.page-header h1 { margin: 0 0 6px; font-size: 26px; }
.page-header p { margin: 0; color: var(--color-text-3); }

.base-url-row { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; margin-bottom: 20px; }
.row-label { font-weight: 600; }
.row-hint { color: var(--color-text-3); font-size: 12px; }
.inline-code { padding: 2px 6px; border-radius: 3px; background: var(--color-fill-2); font-size: 12px; }

.step-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: 12px; margin-bottom: 20px; }
.step-card { padding: 16px; border: 1px solid var(--color-border-2); border-radius: 6px; background: var(--color-bg-2); }
.step-no { display: inline-flex; align-items: center; justify-content: center; width: 24px; height: 24px; border-radius: 50%; background: rgb(var(--primary-6)); color: #fff; font-size: 13px; font-weight: 600; }
.step-card h3 { margin: 10px 0 6px; font-size: 15px; }
.step-card p { margin: 0 0 12px; color: var(--color-text-2); font-size: 13px; line-height: 1.6; }

.code-card { border: 1px solid var(--color-border-2); border-radius: 6px; overflow: hidden; }
.code-head { display: flex; align-items: center; justify-content: space-between; padding: 6px 12px; background: var(--color-fill-2); font-size: 12px; color: var(--color-text-2); }
.code-block { margin: 0; padding: 14px; overflow: auto; background: var(--color-bg-2); font-size: 12px; line-height: 1.6; }
.code-note { padding: 8px 12px; border-top: 1px solid var(--color-border-2); color: var(--color-text-3); font-size: 12px; }

.toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin-bottom: 16px; }
.model-search { width: 300px; max-width: 100%; }
.category-filter { max-width: 100%; overflow-x: auto; white-space: nowrap; flex-shrink: 0; }
.category-filter :deep(.arco-radio-button), .category-filter :deep(.arco-radio-button-content) { flex-shrink: 0; white-space: nowrap; }
.count { color: var(--color-text-3); font-size: 12px; }

.model-group { margin-bottom: 24px; }
.group-title { display: flex; align-items: center; gap: 8px; margin: 0 0 12px; font-size: 15px; }
.model-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 12px; }
.model-card { display: flex; flex-direction: column; gap: 8px; padding: 14px; border: 1px solid var(--color-border-2); border-radius: 6px; background: var(--color-bg-2); }
.model-title { font-weight: 600; }
.model-id { color: var(--color-text-3); font-size: 12px; overflow-wrap: anywhere; }
.model-tags, .model-ops { display: flex; flex-wrap: wrap; gap: 4px; min-height: 22px; }
.model-card .arco-btn { align-self: flex-start; }

.example-body { display: flex; flex-direction: column; gap: 12px; }
.example-toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; }

.faq-answer { margin: 0; color: var(--color-text-2); line-height: 1.7; }

@media (max-width: 640px) {
  .help-page { padding: 16px; }
  .page-header { flex-direction: column; }
  .model-search { width: 100%; }
}
</style>
