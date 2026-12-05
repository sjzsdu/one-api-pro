// modelHelp.test.mjs 帮助中心工具函数回归测试
// Regression tests for help-center filtering and example availability.
// 版本: v0.0.29
// 日期: 2026-12-05
// 作者: Codex
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { HELP_OPERATIONS, filterHelpModels, helpModelOperations, isOperationCallable } from './modelHelp.js'

test('operation reference rows have unique operations and versioned paths', () => {
  const operations = HELP_OPERATIONS.map(item => item.operation)
  assert.equal(new Set(operations).size, operations.length)
  for (const item of HELP_OPERATIONS) {
    assert.match(item.path, /^\/v1\//)
    assert.equal(item.method, 'POST')
    assert.ok(item.fields.length > 0)
  }
})

test('filterHelpModels matches id and display name but ignores blank queries', () => {
  const models = [
    { model_name: 'qwen3-max', display_name: '通义千问 Max' },
    { model_name: 'wan2.7-image', display_name: 'Wan Image' },
  ]
  assert.equal(filterHelpModels(models, 'Qwen').length, 1)
  assert.equal(filterHelpModels(models, '通义').length, 1)
  assert.equal(filterHelpModels(models, '  ').length, 2)
  assert.equal(filterHelpModels(models, 'missing').length, 0)
})

test('isOperationCallable rejects realtime-only modes and empty gateway support', () => {
  const realtime = { capabilities: { operations: { 'chat.generate': { modes: ['realtime'] } } } }
  assert.equal(isOperationCallable(realtime, 'chat.generate'), false)
  const streaming = { capabilities: { operations: { 'chat.generate': { modes: ['stream'] } } } }
  assert.equal(isOperationCallable(streaming, 'chat.generate'), false)
  const sync = { capabilities: { operations: { 'chat.generate': { modes: ['sync'] } } } }
  assert.equal(isOperationCallable(sync, 'chat.generate'), true)
  const emptySupport = { capabilities: { operations: { 'chat.generate': { modes: ['sync'] } } }, gateway_support: { 'chat.generate': [] } }
  assert.equal(isOperationCallable(emptySupport, 'chat.generate'), false)
})

test('helpModelOperations keeps only operations with callable examples', () => {
  const image = helpModelOperations({
    model_name: 'wan2.7-image',
    capabilities: { primary_category: 'image', operations: { 'image.edit': { modes: ['sync'] }, 'image.generate': { modes: ['sync'] } } },
  })
  assert.equal(image[0], 'image.generate')
  assert.ok(image.includes('image.edit'))
  const unknown = helpModelOperations({ model_name: 'custom-model', capabilities: { operations: { 'unknown.op': { modes: ['sync'] } } } })
  assert.equal(unknown.length, 0)
})
