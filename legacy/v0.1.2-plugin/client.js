window.__ModuleLoader__.load({
  id: 'dsh-chmlfrp',
  factory(require) {
    const React = require('react')
    const h = React.createElement
    const useState = React.useState
    const useEffect = React.useEffect
    const useCallback = React.useCallback

    async function bridge(op, extra) {
      const payload = Object.assign({ op }, extra || {})
      const res = await fetch('/api/chmlfrp/bridge', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      })
      let data = null
      try { data = await res.json() } catch (e) { throw new Error('插件桥返回异常（HTTP ' + res.status + '）') }
      if (!data || data.ok !== true) throw new Error((data && data.error) || '操作失败')
      return data
    }

    function fmtTime(v) {
      const n = Number(v)
      if (!Number.isFinite(n) || n <= 0) return ''
      try { return new Date(n).toLocaleString() } catch (e) { return String(v) }
    }

    const styles = {
      wrap: { display: 'flex', flexDirection: 'column', gap: '14px', padding: '2px 0', fontSize: 13, lineHeight: 1.6, color: 'var(--dsw-alias-label-primary, inherit)' },
      title: { margin: 0, fontSize: 14, fontWeight: 600 },
      section: { display: 'flex', flexDirection: 'column', gap: 8, paddingTop: 12, borderTop: '1px solid var(--dsw-alias-border-l4, rgba(128,128,128,0.25))' },
      sectionTitle: { fontSize: 13, fontWeight: 600 },
      row: { display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' },
      item: { display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap', padding: '2px 0' },
      input: { flex: 1, minWidth: 240, padding: '6px 8px', borderRadius: 8, border: '1px solid var(--dsw-alias-border-l4, rgba(128,128,128,0.35))', background: 'transparent', color: 'inherit', fontSize: 13 },
      textarea: { flex: 1, minWidth: 240, padding: '6px 8px', borderRadius: 8, border: '1px solid var(--dsw-alias-border-l4, rgba(128,128,128,0.35))', background: 'transparent', color: 'inherit', fontSize: 12, fontFamily: 'inherit', resize: 'vertical' },
      btn: { padding: '4px 12px', borderRadius: 8, border: '1px solid var(--dsw-alias-border-l4, rgba(128,128,128,0.35))', background: 'var(--dsw-alias-bg-layer-3, transparent)', color: 'inherit', fontSize: 12, cursor: 'pointer' },
      muted: { color: 'var(--dsw-alias-label-secondary, inherit)', fontSize: 12, opacity: 0.85 },
      error: { padding: '6px 10px', borderRadius: 8, border: '1px solid var(--dsw-alias-border-l4, rgba(200,60,60,0.5))', color: 'var(--dsw-alias-label-primary, inherit)' },
      message: { padding: '6px 10px', borderRadius: 8, border: '1px solid var(--dsw-alias-border-l4, rgba(60,160,90,0.5))', fontSize: 12 },
      pre: { margin: 0, padding: 8, borderRadius: 8, background: 'var(--dsw-alias-bg-layer-3, rgba(128,128,128,0.1))', whiteSpace: 'pre-wrap', wordBreak: 'break-all', fontSize: 12, maxHeight: 220, overflow: 'auto' },
      link: { color: 'var(--dsw-alias-label-link, #3b82f6)' },
      linkBtn: { padding: '4px 12px', borderRadius: 8, border: '1px solid var(--dsw-alias-border-l4, rgba(128,128,128,0.35))', background: 'var(--dsw-alias-bg-layer-3, transparent)', color: 'inherit', fontSize: 12, cursor: 'pointer', textDecoration: 'none', display: 'inline-block' },
    }

    function Panel() {
      const [state, setState] = useState(null)
      const [error, setError] = useState('')
      const [message, setMessage] = useState('')
      const [busy, setBusy] = useState('')
      const [address, setAddress] = useState('')
      const [callback, setCallback] = useState('')
      const [log, setLog] = useState(null)

      const refresh = useCallback(async () => {
        try {
          const s = await bridge('state', {})
          setState(s)
          setError('')
        } catch (e) { setError(String((e && e.message) || e)) }
      }, [])

      useEffect(() => { refresh() }, [refresh])

      const run = useCallback(async (op, extra, okText) => {
        setBusy(op); setError(''); setMessage('')
        const ex = extra || {}
        try {
          const r = await bridge(op, ex)
          if (op === 'logs') setLog({ key: ex.key, text: typeof r.log === 'string' ? (r.log || '(空)') : '' })
          if (okText) setMessage(okText)
          await refresh()
        } catch (e) {
          setError(String((e && e.message) || e))
        } finally { setBusy('') }
      }, [refresh])

      if (!state) {
        return h('div', { style: styles.wrap },
          h('div', { style: styles.muted }, '正在读取 ChmlFrp 状态…'),
          error ? h('div', { style: styles.error }, error) : null,
        )
      }

      const core = state.core || { connected: false }
      const account = state.account || { logged_in: false }
      const tunnels = Array.isArray(state.tunnels) ? state.tunnels : []
      const instances = Array.isArray(state.instances) ? state.instances : []
      const disabled = !!busy

      return h('div', { style: styles.wrap },
        h('div', null,
          h('h3', { style: styles.title }, 'ChmlFrp 隧道管理'),
          h('div', { style: styles.muted }, 'SSO 登录状态保存在插件凭据中；隧道操作由独立的核心程序执行。')
        ),
        error ? h('div', { style: styles.error }, error) : null,
        message ? h('div', { style: styles.message }, message) : null,

        h('div', { style: styles.section },
          h('div', { style: styles.sectionTitle }, '核心程序'),
          core.connected
            ? h('div', { style: styles.row },
                h('span', null, '已连接：' + core.url + (core.version ? ('（v' + core.version + '）') : '')),
                h('button', { style: styles.btn, disabled: disabled, onClick: function () { run('core_clear', {}, '已断开核心连接') } }, '断开')
              )
            : h('div', null,
                h('div', { style: styles.muted }, '① 下载并运行核心程序（运行后终端会打印连接地址）。② 把连接地址粘贴到下面，测试并保存。'),
                (function () {
                  const dl = state.download || {}
                  if (dl.supported && dl.url) {
                    return h('div', { style: styles.row },
                      h('a', { style: styles.linkBtn, href: dl.url, target: '_blank', rel: 'noreferrer' }, '下载核心程序（' + dl.file_name + '）'),
                      h('a', { style: styles.link, href: dl.release_page || '#', target: '_blank', rel: 'noreferrer' }, '其他平台 / Release 页面')
                    )
                  }
                  return h('div', { style: styles.row },
                    h('span', { style: styles.muted }, '当前系统（' + (dl.platform || '?') + '/' + (dl.arch || '?') + '）暂无预构建核心程序：'),
                    h('a', { style: styles.link, href: dl.release_page || '#', target: '_blank', rel: 'noreferrer' }, '前往 Release 页面手动下载')
                  )
                })(),
                h('div', { style: styles.row },
                  h('input', { style: styles.input, placeholder: 'http://127.0.0.1:19600/?token=...&renew=...', value: address, onChange: function (e) { setAddress(e.target.value) } }),
                  h('button', { style: styles.btn, disabled: disabled, onClick: function () { run('core_test', { address: address }, '连接测试成功') } }, '测试连接'),
                  h('button', { style: styles.btn, disabled: disabled, onClick: function () { run('core_save', { address: address }, '核心连接已保存') } }, '保存并连接')
                ),
                core.error ? h('div', { style: styles.muted }, '未连接：' + core.error) : null
              )
        ),

        h('div', { style: styles.section },
          h('div', { style: styles.sectionTitle }, '账号（ChmlFrp SSO）'),
          account.logged_in
            ? h('div', { style: styles.row },
                h('span', null, '已登录：' + account.username + (account.expires_at ? ('（令牌到期：' + fmtTime(account.expires_at) + '）') : '')),
                h('button', { style: styles.btn, disabled: disabled, onClick: function () { run('sso_refresh', {}, '令牌已刷新') } }, '刷新令牌'),
                h('button', { style: styles.btn, disabled: disabled, onClick: function () { run('sso_logout', {}, '已退出登录') } }, '退出登录')
              )
            : h('div', null,
                h('div', { style: styles.muted }, '仅支持 SSO：点击「打开授权页」登录 ChmlFrp，完成后把浏览器跳转回来的整条地址粘到下面。'),
                h('div', { style: styles.row },
                  h('a', { style: styles.link, href: state.authorize_url || '#', target: '_blank', rel: 'noreferrer' }, '打开授权页 ↗')
                ),
                h('div', { style: styles.row },
                  h('textarea', { style: styles.textarea, rows: 2, placeholder: 'https://example.com/#access_token=...&refresh_token=...&expires_at=...', value: callback, onChange: function (e) { setCallback(e.target.value) } })
                ),
                h('div', { style: styles.row },
                  h('button', { style: styles.btn, disabled: disabled, onClick: function () { run('sso_callback', { url: callback }, 'SSO 登录成功') } }, '提交并登录')
                )
              )
        ),

        account.logged_in && core.connected ? h('div', { style: styles.section },
          h('div', { style: styles.sectionTitle }, '隧道' + (state.tunnels_error ? ('（列表错误：' + state.tunnels_error + '）') : '')),
          tunnels.length === 0
            ? h('div', { style: styles.muted }, '没有隧道（或尚未加载）')
            : h('div', null, tunnels.map(function (t) {
                return h('div', { key: 't' + t.id, style: styles.item },
                  h('span', null, '#' + t.id + ' ' + (t.name || '') + ' · ' + (t.node || '') + ' · ' + (t.type || '') + ' · ' + (t.state || t.nodestate || '')),
                  h('button', { style: styles.btn, disabled: disabled, onClick: function () { run('start', { ids: String(t.id), mode: 'auto' }, '已请求启动隧道 #' + t.id) } }, '启动')
                )
              }))
        ) : null,

        h('div', { style: styles.section },
          h('div', { style: styles.sectionTitle }, '本地 frpc 实例'),
          instances.length === 0
            ? h('div', { style: styles.muted }, '暂无实例')
            : h('div', null, instances.map(function (it) {
                const argsText = Array.isArray(it.args) ? it.args.join(' ') : ''
                return h('div', { key: 'i' + it.key, style: styles.item },
                  h('span', null, (it.running ? '● ' : '○ ') + it.key + (it.pid ? (' (pid ' + it.pid + ')') : '') + ' ' + argsText),
                  it.running ? h('button', { style: styles.btn, disabled: disabled, onClick: function () { run('stop', { key: it.key }, '已停止 ' + it.key) } }, '停止') : null,
                  it.running ? h('button', { style: styles.btn, disabled: disabled, onClick: function () { run('restart', { key: it.key }, '已重启 ' + it.key) } }, '重启') : null,
                  h('button', { style: styles.btn, disabled: disabled, onClick: function () { run('logs', { key: it.key, lines: 80 }, '') } }, '日志')
                )
              }))
        ),

        log ? h('div', { style: styles.section },
          h('div', { style: styles.sectionTitle }, '日志：' + log.key),
          h('pre', { style: styles.pre }, log.text)
        ) : null,

        h('div', { style: styles.row },
          h('button', { style: styles.btn, disabled: disabled, onClick: function () { refresh() } }, '刷新状态')
        )
      )
    }

    return {
      inject: ['slots'],
      apply(ctx) {
        ctx.slots.inject('plugins.bundle.config', function () {
          return ctx.slots.register({
            name: 'plugins.bundle.config',
            key: 'dsh-chmlfrp',
          }, Panel)
        })
      },
    }
  },
})
