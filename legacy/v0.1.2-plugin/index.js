/**
 * dsh-chmlfrp Host plugin.
 *
 * Responsibilities:
 *  - SSO session (access/refresh tokens) persisted only in DSH credentials
 *  - DSH agent tools that operate ChmlFrp tunnels through the standalone core
 *  - Same-origin bridge route used by the plugin page (plugins.bundle.config)
 *
 * The core program is a separate process (http://host:port + token/renew) and
 * never persists SSO tokens; access tokens travel per request only.
 */
const PLUGIN = 'dsh-chmlfrp'
const CORE_KEY = PLUGIN + '/core'
const SSO_KEY = PLUGIN + '/sso'
const CHML_API = process.env.CHMLFRP_API_BASE || 'https://cf-v2.uapis.cn'
const AUTHORIZE_URL = CHML_API + '/sso/authorize?return_url=' + encodeURIComponent('https://example.com/')

export const name = PLUGIN
export const inject = ['tools', 'credentials', 'connection']

function jsonResponse(obj, status) {
  return new Response(JSON.stringify(obj), {
    status: status || 200,
    headers: { 'content-type': 'application/json; charset=utf-8', 'cache-control': 'no-store' },
  })
}

function errMessage(e) {
  return (e && e.message) ? String(e.message) : String(e)
}

function parseCoreAddress(input) {
  const raw = String(input || '').trim()
  if (!raw) throw new Error('请粘贴核心程序终端打印的连接地址')
  let u
  try {
    u = new URL(raw.indexOf('://') >= 0 ? raw : 'http://' + raw)
  } catch {
    throw new Error('连接地址格式无效')
  }
  if (u.protocol !== 'http:' && u.protocol !== 'https:') throw new Error('连接地址只支持 http/https')
  const readParams = (s) => {
    const out = {}
    try {
      const p = new URLSearchParams(s)
      for (const [k, v] of p) { if (!(k in out)) out[k] = v }
    } catch {}
    return out
  }
  const params = Object.assign({},
    readParams(u.search.replace(/^\?/, '')),
    readParams(u.hash.replace(/^#/, '')))
  const url = (u.origin + u.pathname).replace(/\/+$/, '')
  return {
    url,
    token: params.token || params.session || params.t || '',
    renew: params.renew || params.r || '',
  }
}

async function httpJson(url, options, timeoutMs) {
  let res
  try {
    res = await fetch(url, Object.assign({}, options, { signal: AbortSignal.timeout(timeoutMs || 20000) }))
  } catch (e) {
    const msg = errMessage(e)
    if (/timeout|aborted/i.test(msg)) throw new Error('请求超时: ' + url.replace(/[?#].*$/, ''))
    throw new Error('无法连接 ' + url.replace(/[?#].*$/, '') + '（' + msg + '）')
  }
  let text = ''
  try { text = await res.text() } catch {}
  let data = null
  if (text) { try { data = JSON.parse(text) } catch {} }
  return { status: res.status, data, text }
}

function parseSsoCallback(input) {
  const s = String(input || '').trim()
  if (!s) throw new Error('请粘贴 SSO 登录后跳转回来的完整地址')
  let paramStr = ''
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(s)) {
    let u
    try { u = new URL(s) } catch { throw new Error('回调地址格式无效') }
    if (u.hash && u.hash.length > 1) paramStr = u.hash.slice(1)
    else if (u.search && u.search.length > 1) paramStr = u.search.slice(1)
    else {
      const idx = s.indexOf('#')
      if (idx >= 0) paramStr = s.slice(idx + 1)
    }
  } else if (s.charAt(0) === '#') {
    paramStr = s.slice(1)
  } else {
    paramStr = s.replace(/^\?/, '')
  }
  const p = new URLSearchParams(paramStr)
  const accessToken = (p.get('access_token') || p.get('token') || '').trim()
  const refreshToken = (p.get('refresh_token') || '').trim()
  let expiresAt = null
  const rawExp = p.get('expires_at')
  if (rawExp !== null && rawExp !== '') {
    const n = Number(rawExp)
    if (Number.isFinite(n) && n > 0) expiresAt = n < 1e12 ? n * 1000 : n
  } else {
    const inSeconds = p.get('expires_in')
    if (inSeconds && Number(inSeconds) > 0) expiresAt = Date.now() + Number(inSeconds) * 1000
  }
  if (!accessToken) throw new Error('未在回调地址中找到 access_token；请复制登录后跳转回来的完整地址')
  return { access_token: accessToken, refresh_token: refreshToken, expires_at: expiresAt }
}

function expiresAtFromData(d) {
  if (!d || typeof d !== 'object') return null
  if (d.expires_at !== undefined && d.expires_at !== null && d.expires_at !== '') {
    const n = Number(d.expires_at)
    if (Number.isFinite(n) && n > 0) return n < 1e12 ? n * 1000 : n
  }
  if (d.expires_in !== undefined && Number(d.expires_in) > 0) return Date.now() + Number(d.expires_in) * 1000
  return null
}

async function chmlFetch(path, opts) {
  const o = opts || {}
  const headers = { accept: 'application/json' }
  if (o.token) headers.authorization = 'Bearer ' + o.token
  let body
  if (o.body !== undefined) {
    headers['content-type'] = 'application/json'
    body = JSON.stringify(o.body)
  }
  return httpJson(CHML_API + path, { method: o.method || 'GET', headers, body }, o.timeoutMs || 20000)
}

async function verifyAccessToken(accessToken) {
  const r = await chmlFetch('/userinfo', { token: accessToken })
  const j = r.data || {}
  if (r.status < 200 || r.status >= 300) throw new Error('令牌校验失败（HTTP ' + r.status + '）')
  if (j.state && j.state !== 'success') throw new Error('令牌校验失败：' + (j.msg || 'userinfo 返回失败'))
  if (j.code !== undefined && j.code !== 200 && j.code !== 0) throw new Error('令牌校验失败：' + (j.msg || ('code ' + j.code)))
  const data = (j.data && typeof j.data === 'object') ? j.data : j
  if (!data || typeof data !== 'object' || !data.username) throw new Error('令牌校验失败：userinfo 未返回有效用户')
  return data
}

export function apply(ctx) {
  const creds = ctx.credentials

  async function readGrant(key) {
    const rec = await creds.readRecord(key)
    if (!rec || rec.kind !== 'grant') return null
    return rec.payload || null
  }
  async function writeGrant(key, payload) {
    await creds.modifyRecord(key, async () => ({ kind: 'grant', payload }))
  }
  async function clearGrant(key) {
    await creds.deleteRecord(key)
  }

  // ---------- core (standalone program) ----------
  async function rawCoreRequest(core, path, opts) {
    const o = opts || {}
    const headers = Object.assign({}, o.headers || {})
    if (o.token) headers['X-Chmlfrp-Core-Token'] = o.token
    let body
    if (o.body !== undefined) {
      headers['content-type'] = 'application/json'
      body = JSON.stringify(o.body)
    }
    return httpJson(core.url + path, { method: o.method || 'GET', headers, body }, o.timeoutMs || 20000)
  }

  async function renewCoreSession(core) {
    if (!core || !core.renew || !core.url) return null
    const r = await rawCoreRequest(core, '/api/auth/renew', { method: 'POST', body: { renew_token: core.renew } })
    const d = r.data || {}
    if (r.status === 200 && d.ok === true && d.session_token) {
      const next = Object.assign({}, core, { session: d.session_token })
      await writeGrant(CORE_KEY, next)
      return next
    }
    return null
  }

  async function coreCall(path, opts) {
    let core = await readGrant(CORE_KEY)
    if (!core || !core.url) throw new Error('尚未连接 ChmlFrp 核心程序：请在插件页填入核心终端打印的连接地址并测试连接')
    const o = opts || {}
    let r = await rawCoreRequest(core, path, Object.assign({}, o, { token: core.session || '' }))
    if (r.status === 401 && core.renew) {
      const renewed = await renewCoreSession(core)
      if (renewed) {
        core = renewed
        r = await rawCoreRequest(core, path, Object.assign({}, o, { token: core.session || '' }))
      }
    }
    if (r.status === 401) throw new Error('核心程序拒绝了本机令牌（可能已在终端 revoke），请在插件页重新填入核心终端打印的连接地址')
    const d = r.data
    if (!d || typeof d !== 'object') throw new Error('核心程序返回异常（HTTP ' + r.status + '）')
    if (d.ok !== true) throw new Error(String(d.error || '核心程序返回失败'))
    return d
  }

  async function testCoreAddress(address) {
    const parsed = parseCoreAddress(address)
    let ping
    try { ping = await httpJson(parsed.url + '/api/ping', {}, 8000) }
    catch (e) { throw new Error('无法连接核心程序：' + errMessage(e)) }
    const pj = ping.data || {}
    if (ping.status !== 200 || pj.ok !== true || pj.service !== 'chmlfrp-core') {
      throw new Error('该地址不是 ChmlFrp 核心程序（请确认地址与端口）')
    }
    let session = parsed.token
    if (parsed.renew) {
      const rr = await httpJson(parsed.url + '/api/auth/renew', {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ renew_token: parsed.renew }),
      }, 10000)
      const rd = rr.data || {}
      if (rr.status === 200 && rd.ok === true && rd.session_token) session = rd.session_token
      else throw new Error('续期令牌无效或已被重置，请重新复制核心终端打印的连接地址')
    }
    if (!session) throw new Error('连接地址里缺少令牌：请复制核心终端打印的完整连接地址')
    const st = await httpJson(parsed.url + '/api/status', { headers: { 'X-Chmlfrp-Core-Token': session } }, 10000)
    const sd = st.data || {}
    if (st.status !== 200 || sd.ok !== true) throw new Error('核心令牌校验失败，请重新复制核心终端打印的连接地址')
    return { url: parsed.url, renew: parsed.renew || '', session, version: sd.version || pj.version || '' }
  }

  // ---------- SSO (kept in plugin credentials only) ----------
  async function refreshSso(current) {
    if (!current || !current.refresh_token) throw new Error('缺少 refresh_token，请重新完成 SSO 登录')
    const r = await chmlFetch('/sso/refresh', { method: 'POST', body: { refresh_token: current.refresh_token } })
    const j = r.data || {}
    if (j.success === false) throw new Error('刷新令牌失败：' + (j.message || 'refresh_token 可能已失效'))
    if (r.status < 200 || r.status >= 300) throw new Error('刷新令牌失败（HTTP ' + r.status + '）')
    const d = (j.data && typeof j.data === 'object') ? j.data : j
    const accessToken = d.access_token || d.token
    if (!accessToken) throw new Error('刷新令牌失败：接口未返回 access_token')
    const next = Object.assign({}, current, {
      access_token: accessToken,
      refresh_token: d.refresh_token || current.refresh_token,
      expires_at: expiresAtFromData(d) || current.expires_at || null,
      updated_at: Date.now(),
    })
    await writeGrant(SSO_KEY, next)
    return next
  }

  async function ssoLoginFromCallback(rawUrl) {
    const parsed = parseSsoCallback(rawUrl)
    const user = await verifyAccessToken(parsed.access_token)
    const record = {
      access_token: parsed.access_token,
      refresh_token: parsed.refresh_token,
      expires_at: parsed.expires_at,
      username: user.username || '',
      userid: user.id !== undefined && user.id !== null ? String(user.id) : '',
      email: user.email || '',
      updated_at: Date.now(),
    }
    await writeGrant(SSO_KEY, record)
    return record
  }

  async function withSsoCore(path, opts) {
    let sso = await readGrant(SSO_KEY)
    if (!sso || !sso.access_token) throw new Error('尚未登录 ChmlFrp：请先在插件页完成 SSO 登录')
    if (sso.expires_at && Number(sso.expires_at) <= Date.now() + 60000) {
      sso = await refreshSso(sso)
    }
    const o = opts || {}
    const headers = Object.assign({}, o.headers || {}, { 'X-Chmlfrp-Token': sso.access_token })
    try {
      return await coreCall(path, Object.assign({}, o, { headers }))
    } catch (e) {
      const m = errMessage(e)
      if (/token|令牌|登录|过期|未授权|unauthorized|401/i.test(m)) {
        let sso2
        try { sso2 = await refreshSso(sso) } catch { throw new Error('登录已失效，请重新完成 SSO 登录：' + m) }
        const headers2 = Object.assign({}, o.headers || {}, { 'X-Chmlfrp-Token': sso2.access_token })
        return await coreCall(path, Object.assign({}, o, { headers: headers2 }))
      }
      throw e
    }
  }

  async function ssoLogout() {
    const sso = await readGrant(SSO_KEY)
    if (sso && sso.refresh_token) {
      try { await chmlFetch('/sso/logout', { method: 'POST', body: { refresh_token: sso.refresh_token } }) } catch {}
    }
    await clearGrant(SSO_KEY)
    return { ok: true }
  }

  // ---------- shared operations ----------
  async function startTunnels(args) {
    const body = {
      mode: args.mode || 'auto',
      ids: args.ids !== undefined && args.ids !== null ? args.ids : '',
      node: args.node || '',
      protocol: args.protocol || '',
      command: args.command || '',
      key: args.key || '',
    }
    if (body.command) {
      // Raw official one-click command needs no SSO login
      return await coreCall('/api/start', { method: 'POST', body })
    }
    return await withSsoCore('/api/start', { method: 'POST', body })
  }

  const RELEASE_PAGE = 'https://github.com/weimourenvip/dsh-chmlfrp/releases/latest'
  function coreDownloadInfo() {
    const plat = process.platform
    const arch = process.arch
    let name = ''
    if (plat === 'win32') {
      if (arch === 'x64') name = 'chmlfrp-windows-amd64.exe'
      else if (arch === 'ia32') name = 'chmlfrp-windows-386.exe'
      else if (arch === 'arm64') name = 'chmlfrp-windows-arm64.exe'
    } else if (plat === 'linux') {
      const archMap = { x64: 'amd64', ia32: '386', arm64: 'arm64', arm: 'arm', mips: 'mips', mipsel: 'mipsle', mips64: 'mips64', mips64el: 'mips64le', riscv64: 'riscv64' }
      if (archMap[arch]) name = 'chmlfrp-linux-' + archMap[arch] + '.tar.gz'
    }
    const supported = !!name
    return {
      platform: plat,
      arch: arch,
      supported: supported,
      file_name: name,
      url: supported ? RELEASE_PAGE + '/download/' + name : '',
      release_page: RELEASE_PAGE,
    }
  }

  async function buildState() {
    const coreRec = await readGrant(CORE_KEY)
    const ssoRec = await readGrant(SSO_KEY)
    const out = {
      ok: true,
      authorize_url: AUTHORIZE_URL,
      download: coreDownloadInfo(),
      core: { connected: false },
      account: ssoRec
        ? { logged_in: true, username: ssoRec.username || '', email: ssoRec.email || '', expires_at: ssoRec.expires_at || null }
        : { logged_in: false },
      tunnels: [],
      instances: [],
    }
    if (coreRec && coreRec.url) {
      out.core = { connected: false, url: coreRec.url }
      try {
        const st = await coreCall('/api/status')
        out.core = { connected: true, url: coreRec.url, version: st.version || '', port: st.port || 0 }
        out.instances = Array.isArray(st.instances) ? st.instances : []
      } catch (e) {
        out.core.error = errMessage(e)
      }
    }
    if (out.core.connected && ssoRec) {
      try {
        const t = await withSsoCore('/api/tunnels')
        out.tunnels = Array.isArray(t.list) ? t.list : []
      } catch (e) {
        out.tunnels_error = errMessage(e)
      }
    }
    return out
  }

  async function handleBridge(request) {
    try {
      if (request.method === 'GET') {
        const st = await buildState()
        return jsonResponse(Object.assign({ ok: true }, st))
      }
      let body = {}
      try { body = await request.json() } catch { return jsonResponse({ ok: false, error: '请求体不是合法 JSON' }, 400) }
      const op = String((body && body.op) || '')
      const handlers = {
        state: async () => await buildState(),
        core_test: async () => {
          const info = await testCoreAddress(body.address)
          return { ok: true, core: { connected: true, url: info.url, version: info.version } }
        },
        core_save: async () => {
          const info = await testCoreAddress(body.address)
          await writeGrant(CORE_KEY, info)
          return { ok: true, core: { connected: true, url: info.url, version: info.version } }
        },
        core_clear: async () => { await clearGrant(CORE_KEY); return { ok: true } },
        sso_callback: async () => {
          const rec = await ssoLoginFromCallback(body.url)
          return { ok: true, account: { logged_in: true, username: rec.username, email: rec.email, expires_at: rec.expires_at } }
        },
        sso_refresh: async () => {
          const s = await readGrant(SSO_KEY)
          if (!s) throw new Error('尚未登录 ChmlFrp')
          const n = await refreshSso(s)
          return { ok: true, account: { logged_in: true, username: n.username || '', email: n.email || '', expires_at: n.expires_at || null } }
        },
        sso_logout: async () => await ssoLogout(),
        tunnels: async () => {
          const t = await withSsoCore('/api/tunnels')
          return { ok: true, tunnels: Array.isArray(t.list) ? t.list : [] }
        },
        instances: async () => {
          const d = await coreCall('/api/instances')
          return { ok: true, instances: Array.isArray(d.list) ? d.list : [] }
        },
        start: async () => await startTunnels(body),
        stop: async () => {
          const key = body.key || body.id || ''
          if (!key) throw new Error('缺少 key（可传 all 停止全部）')
          const r = await coreCall('/api/stop', { method: 'POST', body: { key: String(key) } })
          return { ok: true, result: r }
        },
        restart: async () => {
          if (!body.key) throw new Error('缺少 key')
          const r = await coreCall('/api/restart', { method: 'POST', body: { key: String(body.key) } })
          return { ok: true, result: r }
        },
        logs: async () => {
          if (!body.key) throw new Error('缺少 key')
          const r = await coreCall('/api/logs?key=' + encodeURIComponent(String(body.key)) + '&lines=' + encodeURIComponent(String(body.lines || 80)))
          return { ok: true, log: typeof r.log === 'string' ? r.log : '' }
        },
      }
      const fn = handlers[op]
      if (!fn) return jsonResponse({ ok: false, error: '未知操作: ' + op }, 400)
      const result = await fn()
      return jsonResponse(Object.assign({ ok: true }, result))
    } catch (e) {
      return jsonResponse({ ok: false, error: errMessage(e) })
    }
  }

  // ---------- agent tools ----------
  const outSchema = { type: 'object', additionalProperties: true }
  const toolResults = []

  function renderResult(_args, value) {
    let text
    try { text = JSON.stringify(value, null, 1) } catch { text = String(value) }
    if (text.length > 12000) text = text.slice(0, 12000) + '\n...(已截断)'
    return [{ type: 'text', text }]
  }

  function makeTool(name, description, parameters, execute) {
    return {
      name,
      description,
      parameters,
      output: { schema: outSchema, render: renderResult },
      async execute(args) { return await execute(args || {}) },
    }
  }

  const tools = [
    makeTool('chmlfrp_status', '查看 ChmlFrp 集成状态：核心是否已连接、SSO 是否已登录、本地 frpc 实例。', { type: 'object', properties: {}, additionalProperties: false }, async () => {
      const st = await buildState()
      return {
        ok: true,
        core: st.core,
        account: st.account,
        instances: st.instances,
      }
    }),
    makeTool('chmlfrp_tunnels', '列出当前账号的全部 ChmlFrp 隧道（需要已登录 SSO 且已连接核心）。', { type: 'object', properties: {}, additionalProperties: false }, async () => {
      const t = await withSsoCore('/api/tunnels')
      const inst = await coreCall('/api/instances').catch(() => ({ list: [] }))
      return { ok: true, tunnels: Array.isArray(t.list) ? t.list : [], instances: Array.isArray(inst.list) ? inst.list : [] }
    }),
    makeTool('chmlfrp_nodes', '列出 ChmlFrp 节点列表及节点状态。', { type: 'object', properties: {}, additionalProperties: false }, async () => {
      const d = await coreCall('/api/nodes')
      return { ok: true, list: d.list === undefined ? null : d.list, stats: d.stats === undefined ? null : d.stats }
    }),
    makeTool('chmlfrp_start', '启动隧道（需要已登录 SSO，除非传 command 一键启动命令）。ids 为隧道 ID，多个用英文逗号分隔，例如 "123,456"。mode 默认 auto（先 -u/-p 一键参数，失败自动切换到配置文件模式）。也支持直接传 command 粘贴官方一键启动命令（不需要登录）。', {
      type: 'object',
      properties: {
        ids: { type: 'string', description: '隧道 ID，逗号分隔，如 "123,456"；command 模式下可省略' },
        mode: { type: 'string', enum: ['auto', 'args', 'config'], description: '启动模式；默认 auto' },
        node: { type: 'string', description: '节点名（config 模式可选）' },
        protocol: { type: 'string', description: '协议参数，如 quic（可选）' },
        command: { type: 'string', description: '官方一键启动命令/参数（如 frpc -u <token> -p 1,2），传了就按原样转发给 frpc' },
        key: { type: 'string', description: '自定义实例 key（可选）' },
      },
      additionalProperties: false,
    }, async (args) => await startTunnels(args)),
    makeTool('chmlfrp_stop', '停止本地运行的 frpc 实例。key 为实例 key（从 chmlfrp_status/chmlfrp_instances 获取）；all=true 停止全部。', {
      type: 'object',
      properties: {
        key: { type: 'string', description: '实例 key' },
        all: { type: 'boolean', description: '为 true 时停止全部本地实例' },
      },
      additionalProperties: false,
    }, async (args) => {
      const key = args.all === true ? 'all' : (args.key || '')
      if (!key) throw new Error('请提供 key 或 all:true')
      return await coreCall('/api/stop', { method: 'POST', body: { key: String(key) } })
    }),
    makeTool('chmlfrp_restart', '重启一个本地 frpc 实例（按 def.key）。', {
      type: 'object',
      properties: { key: { type: 'string', description: '实例 key' } },
      required: ['key'],
      additionalProperties: false,
    }, async (args) => {
      return await coreCall('/api/restart', { method: 'POST', body: { key: String(args.key) } })
    }),
    makeTool('chmlfrp_logs', '读取某个本地 frpc 实例的日志尾部。', {
      type: 'object',
      properties: {
        key: { type: 'string', description: '实例 key' },
        lines: { type: 'integer', description: '返回行数，默认 120' },
      },
      required: ['key'],
      additionalProperties: false,
    }, async (args) => {
      const lines = args.lines === undefined ? 120 : args.lines
      const r = await coreCall('/api/logs?key=' + encodeURIComponent(String(args.key)) + '&lines=' + encodeURIComponent(String(lines)))
      return { ok: true, key: String(args.key), log: r.log || '' }
    }),
    makeTool('chmlfrp_instances', '列出本地 frpc 实例（key、pid、是否运行、令牌已脱敏的参数）。', { type: 'object', properties: {}, additionalProperties: false }, async () => {
      const d = await coreCall('/api/instances')
      return { ok: true, instances: Array.isArray(d.list) ? d.list : [] }
    }),
    makeTool('chmlfrp_config', '生成 ChmlFrp 节点配置文件内容（frpc.ini/toml）；node 为节点名，names 可选（逗号分隔隧道名）。', {
      type: 'object',
      properties: {
        node: { type: 'string', description: '节点名' },
        names: { type: 'string', description: '隧道名，英文逗号分隔（可选，省略为该节点全部隧道）' },
      },
      required: ['node'],
      additionalProperties: false,
    }, async (args) => {
      let path = '/api/tunnel_config?node=' + encodeURIComponent(String(args.node))
      if (args.names) path += '&tunnel_names=' + encodeURIComponent(String(args.names))
      const r = await withSsoCore(path)
      return { ok: true, config: r.config || '' }
    }),
    makeTool('chmlfrp_create', '创建新的 ChmlFrp 隧道（需要已登录 SSO）。tcp/udp 需传 remoteport；http/https 需传 banddomain。', {
      type: 'object',
      properties: {
        tunnelname: { type: 'string', description: '隧道名' },
        node: { type: 'string', description: '节点名' },
        porttype: { type: 'string', enum: ['tcp', 'udp', 'http', 'https'], description: '隧道类型，默认 tcp' },
        localip: { type: 'string', description: '内网 IP，默认 127.0.0.1' },
        localport: { type: 'integer', description: '内网端口' },
        remoteport: { type: 'integer', description: '外网端口（tcp/udp）' },
        banddomain: { type: 'string', description: '绑定域名（http/https）' },
        encryption: { type: 'boolean', description: '是否加密' },
        compression: { type: 'boolean', description: '是否压缩' },
        extraparams: { type: 'string', description: 'frp 额外参数（可选）' },
      },
      required: ['tunnelname', 'node', 'localport'],
      additionalProperties: false,
    }, async (args) => {
      const payload = {
        tunnelname: args.tunnelname, node: args.node, porttype: args.porttype || 'tcp',
        localip: args.localip || '127.0.0.1', localport: args.localport,
        remoteport: args.remoteport === undefined ? 0 : args.remoteport,
        banddomain: args.banddomain || '', encryption: !!args.encryption,
        compression: !!args.compression, extraparams: args.extraparams || '',
      }
      return await withSsoCore('/api/tunnels/create', { method: 'POST', body: payload })
    }),
    makeTool('chmlfrp_update', '修改已有的 ChmlFrp 隧道（需要已登录 SSO）。tunnelid 必填（隧道 ID）。', {
      type: 'object',
      properties: {
        tunnelid: { type: 'string', description: '隧道 ID' },
        tunnelname: { type: 'string', description: '隧道名' },
        node: { type: 'string', description: '节点名' },
        porttype: { type: 'string', enum: ['tcp', 'udp', 'http', 'https'], description: '隧道类型' },
        localip: { type: 'string', description: '内网 IP' },
        localport: { type: 'integer', description: '内网端口' },
        remoteport: { type: 'integer', description: '外网端口（tcp/udp）' },
        banddomain: { type: 'string', description: '绑定域名（http/https）' },
        encryption: { type: 'boolean', description: '是否加密' },
        compression: { type: 'boolean', description: '是否压缩' },
        extraparams: { type: 'string', description: 'frp 额外参数' },
      },
      required: ['tunnelid'],
      additionalProperties: false,
    }, async (args) => {
      const payload = {
        tunnelid: String(args.tunnelid),
        tunnelname: args.tunnelname === undefined ? '' : String(args.tunnelname),
        node: args.node === undefined ? '' : String(args.node),
        porttype: args.porttype || 'tcp',
        localip: args.localip || '127.0.0.1',
        localport: args.localport === undefined ? 0 : args.localport,
        remoteport: args.remoteport === undefined ? 0 : args.remoteport,
        banddomain: args.banddomain || '',
        encryption: !!args.encryption,
        compression: !!args.compression,
        extraparams: args.extraparams || '',
      }
      return await withSsoCore('/api/tunnels/update', { method: 'POST', body: payload })
    }),
    makeTool('chmlfrp_delete', '删除指定的 ChmlFrp 隧道（不可恢复，需要已登录 SSO）。', {
      type: 'object',
      properties: { id: { type: 'string', description: '隧道 ID' } },
      required: ['id'],
      additionalProperties: false,
    }, async (args) => {
      return await withSsoCore('/api/tunnels/delete', { method: 'POST', body: { id: String(args.id) } })
    }),
    makeTool('chmlfrp_run', '转发官方一键启动命令（frpc -u <token> -p <ids> 或 ./frpc 参数）给核心程序直接启动，不需要 SSO 登录。', {
      type: 'object',
      properties: { command: { type: 'string', description: '从 ChmlFrp 面板复制的官方一键启动命令/参数' } },
      required: ['command'],
      additionalProperties: false,
    }, async (args) => await startTunnels({ command: args.command })),
  ]

  for (const def of tools) {
    toolResults.push(ctx.tools.register(def))
  }

  ctx.effect(() => ctx.connection.fetch.register({
    path: '/api/chmlfrp/bridge',
    methods: ['GET', 'POST'],
    requestBody: 'buffered',
    fetch: handleBridge,
  }), 'dsh-chmlfrp: bridge route')
}
