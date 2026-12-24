import { useCallback, useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { ChevronRight, Copy, KeyRound, Plus, Trash2 } from 'lucide-react'
import { useAuth } from '../../lib/auth'
import { useToast, errText } from '../../lib/toast'
import { marketApi, type Token } from '../../lib/market'
import { getSettings } from '../../lib/sourcing'
import { fmtAgo, fmtDate } from '../../lib/format'
import { Drawer, Empty, Field, Loading, Pill } from '../../components/ui'

type ScopeFilter = 'all' | 'market.ingest' | 'sourcing.agent'

export function IntegrationsSection() {
  const { me, can } = useAuth()
  const toast = useToast()
  const [sp, setSp] = useSearchParams()
  const rawScope = sp.get('scope') as ScopeFilter | null
  const scopeFilter: ScopeFilter = rawScope && ['all', 'market.ingest', 'sourcing.agent'].includes(rawScope) ? rawScope : 'all'

  const canIngest = can('market.import')
  const canSourcingEdit = can('sourcing.edit')
  const canTokens = canIngest || canSourcingEdit
  const canQuote = can('sourcing.admin') || can('sourcing.view')

  const [tokens, setTokens] = useState<Token[] | null>(null)
  const [creating, setCreating] = useState(false)
  const [name, setName] = useState('')
  const [scopes, setScopes] = useState<string[]>([])
  const [plain, setPlain] = useState('')
  const [busy, setBusy] = useState(false)

  const [quoteHost, setQuoteHost] = useState('')
  const [quoteUrl, setQuoteUrl] = useState('')
  const [quoteLoaded, setQuoteLoaded] = useState(!canQuote)

  const loadTokens = useCallback(() => {
    if (!canTokens) return
    marketApi.tokens()
      .then(r => setTokens(r.items || []))
      .catch(e => { toast(errText(e), 'error'); setTokens([]) })
  }, [canTokens, toast])

  useEffect(() => { loadTokens() }, [loadTokens])

  useEffect(() => {
    if (!canQuote) return
    getSettings()
      .then(r => { setQuoteHost(r.quote_host); setQuoteUrl(r.quote_url) })
      .catch(() => {})
      .finally(() => setQuoteLoaded(true))
  }, [canQuote])

  const setScopeFilter = (next: ScopeFilter) => {
    setSp(prev => {
      const n = new URLSearchParams(prev)
      if (next === 'all') n.delete('scope')
      else n.set('scope', next)
      return n
    }, { replace: true })
  }

  const openCreate = () => {
    const def: string[] = []
    if (scopeFilter === 'market.ingest' && canIngest) def.push('market.ingest')
    else if (scopeFilter === 'sourcing.agent' && canSourcingEdit) def.push('sourcing.agent')
    else if (canIngest) def.push('market.ingest')
    else if (canSourcingEdit) def.push('sourcing.agent')
    setScopes(def)
    setName('')
    setPlain('')
    setCreating(true)
  }

  const toggleScope = (sc: string) => setScopes(prev => (prev.includes(sc) ? prev.filter(x => x !== sc) : [...prev, sc]))

  const create = async () => {
    if (!name.trim()) return toast('请输入令牌名称（如「办公室 Chrome」或「本机选品脚本」）', 'error')
    if (scopes.length === 0) return toast('请至少勾选一个授权范围', 'error')
    setBusy(true)
    try {
      const r = await marketApi.createToken(name.trim(), scopes)
      setPlain(r.token)
      setName('')
      loadTokens()
      toast('令牌已生成，请立即复制保存', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  const revoke = async (t: Token) => {
    if (!confirm(`吊销「${t.name}」？使用它的脚本或采集助手会立即失效。`)) return
    try {
      await marketApi.revokeToken(t.id)
      toast('已吊销令牌', 'ok')
      loadTokens()
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  const activeCount = (tokens || []).filter(t => !t.revoked_at).length
  const filteredTokens = (tokens || []).filter(t => scopeFilter === 'all' || (t.scopes || []).includes(scopeFilter))
  const shops = (me?.shops || []).filter(s => !s.archived)

  return (
    <div className="stack">
      {canTokens && (
        <section className="panel">
          <div className="panel-head">
            <div className="titles">
              <div className="panel-title">API 与脚本令牌</div>
              <div className="panel-sub">统一管理数据采集助手（<code>market.ingest</code>）与选品/拍立淘脚本（<code>sourcing.agent</code>）；每人最多 10 个有效令牌</div>
            </div>
            <button type="button" className="btn btn-primary btn-sm" disabled={activeCount >= 10} onClick={openCreate}>
              <Plus />新建令牌
            </button>
          </div>

          <div className="panel-section row between wrap" style={{ gap: 8 }}>
            <div className="segmented">
              <button type="button" className={scopeFilter === 'all' ? 'active' : ''} onClick={() => setScopeFilter('all')}>
                全部{tokens ? ` (${tokens.length})` : ''}
              </button>
              <button type="button" className={scopeFilter === 'market.ingest' ? 'active' : ''} onClick={() => setScopeFilter('market.ingest')}>
                数据采集
              </button>
              <button type="button" className={scopeFilter === 'sourcing.agent' ? 'active' : ''} onClick={() => setScopeFilter('sourcing.agent')}>
                选品脚本
              </button>
            </div>
            <span className="fs-12 t3 mono">生效中 {activeCount} / 10</span>
          </div>

          {!tokens ? (
            <Loading />
          ) : filteredTokens.length === 0 ? (
            <Empty title="暂无符合条件的令牌" desc="点击右上角「新建令牌」，填进浏览器采集助手或本机脚本环境变量。" />
          ) : (
            <div className="list">
              {filteredTokens.map(t => (
                <div key={t.id} className="list-item">
                  <KeyRound className="t3" size={16} />
                  <span className="grow stack" style={{ gap: 2, minWidth: 0 }}>
                    <span className="cell-title inline">
                      <span>{t.name}</span>
                      <span className="mono t4 fs-12">{t.prefix}…</span>
                      {(t.scopes || []).map(sc => (
                        <Pill key={sc} kind={sc === 'sourcing.agent' ? 'pill-purple' : 'pill-info'} dot={false}>
                          {sc === 'sourcing.agent' ? '选品脚本' : '数据采集'}
                        </Pill>
                      ))}
                      {t.revoked_at && <Pill kind="pill-neutral" dot={false}>已吊销</Pill>}
                    </span>
                    <span className="fs-12 t3">
                      建于 {fmtDate(t.created_at)} · {t.last_used_at ? `最近使用 ${fmtAgo(t.last_used_at)}` : '尚未使用'}
                    </span>
                  </span>
                  {!t.revoked_at && (
                    <button type="button" className="btn btn-ghost btn-sm" onClick={() => void revoke(t)}>
                      <Trash2 />吊销
                    </button>
                  )}
                </div>
              ))}
            </div>
          )}
        </section>
      )}

      {canQuote && (
        <section className="panel">
          <div className="panel-head">
            <div className="titles">
              <div className="panel-title">商家报价页入口</div>
              <div className="panel-sub">面向合作商家的免口令只读报价视图，仅展示白名单字段及脱敏规格</div>
            </div>
          </div>
          <div className="panel-pad stack">
            {!quoteLoaded ? (
              <Loading />
            ) : quoteUrl ? (
              <>
                <div className="quote-url-box">
                  <span className="grow">{quoteUrl}</span>
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={async () => {
                      try { await navigator.clipboard.writeText(quoteUrl); toast('已复制报价链接', 'ok') } catch { toast('复制失败', 'error') }
                    }}
                  >
                    <Copy />复制链接
                  </button>
                </div>
                <div className="fs-12 t3">当前 Host：{quoteHost}</div>
              </>
            ) : (
              <div className="fs-12 t3">尚未配置环境变量 <code>QUOTE_HOST</code>，商家端入口未启用。</div>
            )}
          </div>
        </section>
      )}

      {canIngest && (
        <details className="panel settings-collapse">
          <summary>
            <ChevronRight className="collapse-chevron" />
            <div className="collapse-titles">
              <div className="panel-title">浏览器采集助手接入指引</div>
              <div className="panel-sub">Tampermonkey 脚本安装步骤与当前可用店铺 ID 速查</div>
            </div>
          </summary>
          <div className="settings-collapse-body fs-13">
            <div>1. Chrome 安装 Tampermonkey 后导入仓库里的 <code className="mono">tools/采集助手/x-studio-采集助手.user.js</code>（详见同目录 README）。</div>
            <div>2. 在上方新建包含 <code>market.ingest</code> 范围的令牌，将站点地址、令牌、下方对应的店铺 ID 和品类填入脚本菜单。</div>
            <div>3. 打开万相台关键词工具、淘宝搜索结果、淘宝商品页或生意参谋商品页，点击右下角「发送到 X Studio」。</div>
            <div>4. 本机选品与 ADB 拍立淘脚本使用 <code>sourcing.agent</code> 令牌，环境变量为 <code>XSTUDIO_URL</code> 与 <code>XSTUDIO_TOKEN</code>。</div>
            {shops.length > 0 && (
              <div className="table-wrap" style={{ marginTop: 4 }}>
                <table className="table">
                  <thead><tr><th>店铺名称</th><th className="num">店铺 ID</th></tr></thead>
                  <tbody>
                    {shops.map(s => (
                      <tr key={s.id}><td>{s.name}</td><td className="num mono">{s.id}</td></tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        </details>
      )}

      {creating && (
        <Drawer
          title="新建 API / 脚本令牌"
          width={440}
          onClose={() => { setCreating(false); setPlain('') }}
          foot={plain ? (
            <button type="button" className="btn btn-primary" onClick={() => { setCreating(false); setPlain('') }}>我已保存</button>
          ) : (
            <>
              <button type="button" className="btn btn-secondary" onClick={() => setCreating(false)}>取消</button>
              <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void create()}>{busy ? '生成中…' : '生成令牌'}</button>
            </>
          )}
        >
          {plain ? (
            <div className="token-reveal-box">
              <span className="fs-12 t1" style={{ fontWeight: 500 }}>令牌明文仅显示这一次，关闭后将无法再次查看，请立即复制保存：</span>
              <div className="row" style={{ gap: 6 }}>
                <input className="input mono grow" readOnly value={plain} onFocus={e => e.target.select()} />
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  onClick={async () => {
                    try { await navigator.clipboard.writeText(plain); toast('已复制令牌', 'ok') } catch { toast('复制失败', 'error') }
                  }}
                >
                  <Copy />复制
                </button>
              </div>
            </div>
          ) : (
            <div className="stack">
              <Field label="令牌名称" req hint="写明使用的电脑或脚本用途，方便日后吊销">
                <input
                  className="input"
                  autoFocus
                  placeholder="如：办公室 Chrome / 本机选品脚本"
                  value={name}
                  onChange={e => setName(e.target.value)}
                  onKeyDown={e => e.key === 'Enter' && void create()}
                />
              </Field>
              <Field label="授权范围" req>
                <div className="stack" style={{ gap: 8 }}>
                  {canIngest && (
                    <label className="option">
                      <input type="checkbox" className="check" checked={scopes.includes('market.ingest')} onChange={() => toggleScope('market.ingest')} />
                      <div>
                        <div className="title">数据采集 <span className="mono t3 fs-12">market.ingest</span></div>
                        <div className="desc">供浏览器采集助手上报万相台、搜索与商品数据</div>
                      </div>
                    </label>
                  )}
                  {canSourcingEdit && (
                    <label className="option">
                      <input type="checkbox" className="check" checked={scopes.includes('sourcing.agent')} onChange={() => toggleScope('sourcing.agent')} />
                      <div>
                        <div className="title">选品脚本 <span className="mono t3 fs-12">sourcing.agent</span></div>
                        <div className="desc">供本机选品脚本与 ADB 拍立淘调用 /api/sourcing/agent/*</div>
                      </div>
                    </label>
                  )}
                </div>
              </Field>
            </div>
          )}
        </Drawer>
      )}
    </div>
  )
}
