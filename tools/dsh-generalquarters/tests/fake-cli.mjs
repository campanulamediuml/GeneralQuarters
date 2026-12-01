import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { createInterface } from 'node:readline'

const stateDir = process.argv[process.argv.indexOf('-state-dir') + 1]
const server = process.argv[process.argv.indexOf('-server') + 1]
const sessionPath = path.join(stateDir, 'session.json')
mkdirSync(stateDir, { recursive: true })
let session = existsSync(sessionPath) ? JSON.parse(readFileSync(sessionPath, 'utf8')) : null

const lines = createInterface({ input: process.stdin, crlfDelay: Infinity })
lines.on('line', line => {
  const request = JSON.parse(line)
  const respond = result => {
    process.stdout.write(`${JSON.stringify({ id: request.id, ok: true, result })}\n`)
  }
  if (request.method === 'echo' || request.method === 'gq_create') {
    setTimeout(() => respond({ pid: process.pid, cwd: process.cwd(), stateDir, server, params: request.params }), request.params.delay || 0)
  } else if (request.method === 'gq_join') {
    if (request.params.token === 'fail') {
      process.stdout.write(`${JSON.stringify({ id: request.id, ok: false, error: { message: '测试加入失败' } })}\n`)
    } else if (session) {
      process.stdout.write(`${JSON.stringify({ id: request.id, ok: false, error: { message: '此 CLI 已加入房间' } })}\n`)
    } else {
      session = { room_id: `room-${request.params.token}`, faction: request.params.faction, server_url: server }
      writeFileSync(sessionPath, JSON.stringify(session), { mode: 0o600 })
      respond({ joined: true, pid: process.pid, stateDir, ...session })
    }
  } else if (request.method === 'gq_state') {
    respond({ pid: process.pid, session })
  } else if (request.method === 'slow') {
    setTimeout(() => respond({ finished: true }), 5000)
  } else if (request.method === 'error') {
    process.stdout.write(`${JSON.stringify({ id: request.id, ok: false, error: { message: '命令被拒绝', error_code: 'invalid_order' } })}\n`)
  } else if (request.method === 'crash') {
    process.exit(23)
  }
})
