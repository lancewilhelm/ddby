import test from 'node:test'
import assert from 'node:assert/strict'
import { addressNote, agentGuide, agents } from '../src/agents.js'

const url = 'http://ddby.test:3001/mcp'

test('agent guides carry the address and token', () => {
  for (const { id } of agents) {
    const guide = agentGuide(id, url, 'ddby_TOKEN')
    assert.ok(guide.steps.length)
    if (id === 'skishes') continue
    assert.ok(guide.code.includes(url), id)
    assert.ok(guide.code.includes('ddby_TOKEN'), id)
  }
  const config = JSON.parse(agentGuide('other', url, 'ddby_TOKEN').code)
  assert.equal(config.mcpServers.ddby.headers.Authorization, 'Bearer ddby_TOKEN')
})

test('agent guides use a placeholder once the token is gone', () => {
  assert.ok(agentGuide('claude-code', url, '').code.includes('Bearer <your token>'))
})

test('the address note warns about loopback and plain HTTP', () => {
  assert.match(addressNote(new URL('http://localhost:3001')), /only on this computer/)
  assert.match(addressNote(new URL('http://[::1]:3001')), /only on this computer/)
  assert.match(addressNote(new URL('http://192.168.1.20:3001')), /isn’t encrypted/)
  assert.equal(addressNote(new URL('https://ddby.example.test')), '')
})
