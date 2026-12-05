// modelHelp.js 帮助中心：能力端点速查、模型筛选与示例可用性判定
// Help-center helpers: operation reference, model filtering and example availability.
// 版本: v0.0.29
// 日期: 2026-12-05
// 作者: Codex

import { modelCapabilities, modelOperations } from './modelCategory.js'
import { orderExampleOperations } from './modelExamples.js'

// HELP_OPERATIONS 各能力的 HTTP 端点与关键参数，供帮助中心速查表渲染。
// Operation reference rows rendered by the help center endpoint table.
// 版本: v0.0.29
// 日期: 2026-12-05
export const HELP_OPERATIONS = [
  { operation: 'chat.generate', method: 'POST', path: '/v1/chat/completions', fields: ['model', 'messages', 'stream'] },
  { operation: 'image.generate', method: 'POST', path: '/v1/images/generations', fields: ['model', 'prompt', 'size', 'n'] },
  { operation: 'image.edit', method: 'POST', path: '/v1/images/edits', fields: ['model', 'images[]', 'prompt'] },
  { operation: 'audio.speech', method: 'POST', path: '/v1/audio/speech', fields: ['model', 'input', 'voice', 'response_format'] },
  { operation: 'audio.transcribe', method: 'POST', path: '/v1/audio/transcriptions', fields: ['model', 'audio | file'] },
  { operation: 'audio.translate', method: 'POST', path: '/v1/audio/translations', fields: ['model', 'file'] },
  { operation: 'embedding.create', method: 'POST', path: '/v1/embeddings', fields: ['model', 'input'] },
  { operation: 'rerank.score', method: 'POST', path: '/v1/rerank', fields: ['model', 'query', 'documents'] },
  { operation: 'video.generate', method: 'POST', path: '/v1/media/jobs', fields: ['model', 'prompt', 'duration', 'Idempotency-Key'] },
  { operation: 'moderation.check', method: 'POST', path: '/v1/moderations', fields: ['model', 'input'] },
]

// filterHelpModels 按模型名或显示名做不区分大小写的关键字过滤。
// Filters models by id or display name, case-insensitive.
// 版本: v0.0.29
// 日期: 2026-12-05
export function filterHelpModels(models = [], keyword = '') {
  const query = String(keyword || '').trim().toLowerCase()
  if (!query) return models
  return models.filter(model => [model.model_name, model.display_name]
    .filter(Boolean)
    .some(value => String(value).toLowerCase().includes(query)))
}

// isOperationCallable 判断示例所依赖的同步/异步模式是否被模型声明支持。
// gateway_support 只作反向排除：显式声明该操作却给出空模式时才判不可用。
// 版本: v0.0.29
// 日期: 2026-12-05
export function isOperationCallable(model = {}, operation = '') {
  const descriptor = (modelCapabilities(model).operations || {})[operation]
  const modes = descriptor?.modes || []
  if (modes.length && !modes.some(mode => mode === 'sync' || mode === 'async')) return false
  const support = model.gateway_support
  if (support && Object.hasOwn(support, operation) && !(support[operation] || []).length) return false
  return true
}

// helpModelOperations 返回该模型有调用示例且当前模式可执行的能力，主任务在前。
// Returns callable operations that have an example template, primary task first.
// 版本: v0.0.29
// 日期: 2026-12-05
export function helpModelOperations(model = {}) {
  const name = model.model_name || ''
  return orderExampleOperations(name, modelOperations(model))
    .filter(operation => isOperationCallable(model, operation))
}
