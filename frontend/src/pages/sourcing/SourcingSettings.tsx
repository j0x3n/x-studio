import { useCallback, useEffect, useRef, useState } from 'react'
import { Copy, Download, KeyRound, Plus, RefreshCw, Save, Trash2, Upload } from 'lucide-react'
import { useAuth } from '../../lib/auth'
import { useToast, errText } from '../../lib/toast'
import { marketApi, type Token } from '../../lib/market'
import {
  CATEGORIES,
  fmtDateTime,
  getSettings,
  importBundle,
  importSelection,
  localTodayISO,
  patchSettings,
  type BundleImportReport,
  type SelectionImportResult,
} from '../../lib/sourcing'
import { Empty, Field, Loading, Pill, Topbar } from '../../components/ui'

export function SourcingSettings() {
  const { can } = useAuth()
  const toast = useToast()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [quoteHost, setQuoteHost] = useState('')
  const [quoteUrl, setQuoteUrl] = useState('')

  const [title, setTitle] = useState('')
  const [lastLaunchDate, setLastLaunchDate] = useState('')
  const [targets, setTargets] = useState<Record<string, string>>({})
  const [blacklistText, setBlacklistText] = useState('')

  const [importingBundle, setImportingBundle] = useState(false)
  const [bundleReport, setBundleReport] = useState<BundleImportReport | null>(null)
  const [bundleErr, setBundleErr] = useState('')

  const [importingSel, setImportingSel] = useState(false)
  const [selResult, setSelResult] = useState<SelectionImportResult | null>(null)
  const [selErr, setSelErr] = useState('')

  const [tokens, setTokens] = useState<Token[]>([])
  const [tokName, setTokName] = useState('')
  const [tokPlain, setTokPlain] = useState('')
  const [tokBusy, setTokBusy] = useState(false)

  const bundleRef = useRef<HTMLInputElement>(null)
  const selRef = useRef<HTMLInputElement>(null)

  const loadTokens = useCallback(async () => {
    try {
      const r = await marketApi.tokens()
      setTokens((r.items || []).filter(t => (t.scopes || []).includes('sourcing.agent')))
    } catch {
      setTokens([])
    }
  }, [])

  const load = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const resp = await getSettings()
      const s = resp.settings
      setQuoteHost(resp.quote_host)
      setQuoteUrl(resp.quote_url)
      setTitle(s.title)
      setLastLaunchDate(s.last_launch_date || '')
      const pctMap: Record<string, string> = {}
      const keys = new Set([...CATEGORIES, ...Object.keys(s.category_targets || {})])
      for (const k of keys) {
        pctMap[k] = String(Math.round((s.category_targets?.[k] ?? 0) * 1000) / 10)
      }
      setTargets(pctMap)
      setBlacklistText((s.leak_blacklist || []).join('\n'))
    } catch (e) {
      setError(errText(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    if (can('sourcing.admin')) {
      load()
      loadTokens()
    } else setLoading(false)
  }, [can, load, loadTokens])

  const createAgentToken = async () => {
    const nm = tokName.trim()
    if (!nm) {
      toast('请填写令牌名称，如「本机选品脚本」', 'error')
      return
    }
    setTokBusy(true)
    try {
      const r = await marketApi.createToken(nm, ['sourcing.agent'])
      setTokPlain(r.token)
      setTokName('')
      toast('已生成脚本令牌，请立即复制保存', 'ok')
      loadTokens()
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setTokBusy(false)
    }
  }

  const revokeAgentToken = async (t: Token) => {
    if (!confirm(`确认吊销「${t.name}」？使用它的本机脚本将立即失效。`)) return
    try {
      await marketApi.revokeToken(t.id)
      toast('已吊销令牌', 'ok')
      loadTokens()
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  if (!can('sourcing.admin')) {
    return (
      <>
        <Topbar crumbs={['选品', '设置']} />
        <div className="scroll">
          <main className="content">
            <Empty title="需要选品管理员权限" desc="请联系管理员在「账号与权限」中勾选 sourcing.admin。" />
          </main>
        </div>
      </>
    )
  }

  const targetKeys = Object.keys(targets)
  const targetSumPct = Math.round(targetKeys.reduce((acc, k) => acc + (Number(targets[k]) || 0), 0) * 10) / 10
  const targetValid = Math.abs(targetSumPct - 100) <= 1

  const save = async () => {
    if (!targetValid) {
      toast('品类目标占比合计必须等于 100%', 'error')
      return
    }
    setSaving(true)
    try {
      const category_targets: Record<string, number> = {}
      for (const k of targetKeys) {
        category_targets[k] = Number(targets[k] || 0) / 100
      }
      const leak_blacklist = blacklistText
        .split(/\r?\n/)
        .map(s => s.trim())
        .filter(Boolean)
      await patchSettings({
        title: title.trim(),
        last_launch_date: lastLaunchDate.trim(),
        category_targets,
        leak_blacklist,
      })
      toast('选品设置已保存', 'ok')
      load()
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setSaving(false)
    }
  }

  const onBundleFile = async (file: File | undefined) => {
    if (!file) return
    setImportingBundle(true)
    setBundleReport(null)
    setBundleErr('')
    try {
      const rep = await importBundle(file)
      setBundleReport(rep)
      toast('迁移包导入并对账通过', 'ok')
    } catch (e) {
      setBundleErr(errText(e))
      toast(errText(e), 'error')
    } finally {
      setImportingBundle(false)
    }
  }

  const onSelectionFile = async (file: File | undefined) => {
    if (!file) return
    setImportingSel(true)
    setSelResult(null)
    setSelErr('')
    try {
      const text = await file.text()
      const parsed = JSON.parse(text)
      const res = await importSelection(parsed)
      setSelResult(res)
      toast('选品 JSON 导入完成', 'ok')
    } catch (e) {
      setSelErr(errText(e))
      toast(errText(e), 'error')
    } finally {
      setImportingSel(false)
    }
  }

  return (
    <>
      <Topbar crumbs={['选品', '设置']}>
        <button type="button" className="btn btn-primary" disabled={saving || !targetValid || loading} onClick={save}>
          <Save />{saving ? '保存中…' : '保存设置'}
        </button>
      </Topbar>

      <div className="scroll">
        <main className="content sourcing-page sc-stack">
          {error && (
            <div className="sc-error">
              <span>加载失败：{error}</span>
              <button type="button" className="btn btn-secondary btn-sm" onClick={load}><RefreshCw />重试</button>
            </div>
          )}

          {loading ? (
            <Loading />
          ) : (
            <>
              <section className="sc-card">
                <h2 className="sc-card-title">商家报价页</h2>
                {quoteUrl ? (
                  <>
                    <div className="sc-quote-url">
                      <span style={{ flex: 1 }}>{quoteUrl}</span>
                      <button
                        type="button"
                        className="btn btn-secondary btn-sm"
                        onClick={async () => {
                          try { await navigator.clipboard.writeText(quoteUrl); toast('已复制报价链接', 'ok') } catch { toast('复制失败', 'error') }
                        }}
                      >
                        <Copy />复制
                      </button>
                    </div>
                    <span className="sc-sub">当前 Host：{quoteHost}。已按配置免口令直达，仅展示在选且未跳过的白名单字段及脱敏规格。</span>
                  </>
                ) : (
                  <span className="sc-sub">尚未配置环境变量 <code>QUOTE_HOST</code>，商家端入口未启用。</span>
                )}
              </section>

              <section className="sc-card">
                <h2 className="sc-card-title">基础信息</h2>
                <Field label="工作台标题">
                  <input className="input" value={title} onChange={e => setTitle(e.target.value)} />
                </Field>
                <Field
                  label="最近上新日期（手动记录）"
                  hint="用于总览「距上次上新」提醒，与商品库已上架时间取较晚者；留空则仅看商品库"
                >
                  <div className="sc-row">
                    <input
                      className="input"
                      type="date"
                      max={localTodayISO()}
                      style={{ width: 170, flex: '0 0 auto' }}
                      value={lastLaunchDate}
                      onChange={e => setLastLaunchDate(e.target.value)}
                    />
                    <button type="button" className="btn btn-secondary btn-sm" onClick={() => setLastLaunchDate(localTodayISO())}>
                      设为今天
                    </button>
                    {lastLaunchDate && (
                      <button type="button" className="btn btn-ghost btn-sm" onClick={() => setLastLaunchDate('')}>
                        清空
                      </button>
                    )}
                  </div>
                </Field>
              </section>

              <section className="sc-card">
                <div className="sc-card-head">
                  <h2 className="sc-card-title">六大品类目标占比 (%)</h2>
                  <Pill kind={targetValid ? 'pill-success' : 'pill-danger'} dot={false}>
                    合计 {targetSumPct}%
                  </Pill>
                </div>
                <div className="sc-target-grid">
                  {targetKeys.map(k => (
                    <Field key={k} label={k}>
                      <input
                        className="input mono"
                        type="number"
                        step="0.1"
                        inputMode="decimal"
                        value={targets[k]}
                        onChange={e => setTargets(prev => ({ ...prev, [k]: e.target.value }))}
                      />
                    </Field>
                  ))}
                </div>
                {!targetValid && <span style={{ color: 'var(--danger-text)', fontSize: 12 }}>占比合计必须等于 100% 才可保存。</span>}
              </section>

              <section className="sc-card">
                <h2 className="sc-card-title">供应商脱敏黑名单</h2>
                <span className="sc-sub">每行一个词，大小写不敏感；命中时从商家报价页规格说明中删除。纯英文词按字母边界匹配，避免误伤 diameter 等单词内部。</span>
                <textarea
                  className="input mono"
                  rows={8}
                  style={{ height: 'auto', paddingBlock: 8 }}
                  value={blacklistText}
                  onChange={e => setBlacklistText(e.target.value)}
                />
                <div>
                  <button type="button" className="btn btn-primary" disabled={saving || !targetValid} onClick={save}>
                    <Save />{saving ? '保存中…' : '保存全部设置'}
                  </button>
                </div>
              </section>

              <section className="sc-card">
                <h2 className="sc-card-title">导入与导出</h2>
                <div className="sc-row">
                  <a className="btn btn-secondary" href="/api/sourcing/export/csv" download="sourcing_list.csv"><Download />导出 CSV</a>
                  <a className="btn btn-secondary" href="/api/sourcing/export/md" download="sourcing_list.md"><Download />导出 Markdown</a>
                  <a className="btn btn-secondary" href="/api/sourcing/export/json" download="sourcing_backup.json"><Download />导出 JSON</a>
                </div>

                <div className="sc-row" style={{ paddingTop: 8, borderTop: '1px solid var(--divider)' }}>
                  <input
                    ref={bundleRef}
                    type="file"
                    accept=".zip,application/zip"
                    hidden
                    onChange={e => { onBundleFile(e.target.files?.[0]); e.target.value = '' }}
                  />
                  <button type="button" className="btn btn-secondary" disabled={importingBundle} onClick={() => bundleRef.current?.click()}>
                    <Upload />{importingBundle ? '导入对账中…' : '导入迁移包 (.zip)'}
                  </button>
                  <input
                    ref={selRef}
                    type="file"
                    accept=".json,application/json"
                    hidden
                    onChange={e => { onSelectionFile(e.target.files?.[0]); e.target.value = '' }}
                  />
                  <button type="button" className="btn btn-secondary" disabled={importingSel} onClick={() => selRef.current?.click()}>
                    <Upload />{importingSel ? '导入中…' : '导入选品 JSON'}
                  </button>
                </div>

                {bundleErr && <div className="sc-report err">迁移包导入失败：{bundleErr}</div>}
                {bundleReport && (
                  <div className={'sc-report' + (bundleReport.reconciled ? '' : ' err')}>
                    对账状态：{bundleReport.reconciled ? '通过' : '存在差异'} · 新增 {bundleReport.items_inserted} / 更新 {bundleReport.items_updated} / 跳过 {bundleReport.items_skipped} ·
                    主推 {bundleReport.main_count} / 替补 {bundleReport.backup_count} / 淘汰 {bundleReport.eliminated_count} / P0 {bundleReport.p0_active_count} ·
                    商家报价 {bundleReport.supplier_quoted} / 链接 {bundleReport.links_count} / 图片 {bundleReport.media_count} / 备注 {bundleReport.notes_count}
                  </div>
                )}
                {selErr && <div className="sc-report err">选品 JSON 导入失败：{selErr}</div>}
                {selResult && (
                  <div className="sc-report">
                    导入完成：新增主推 {selResult.main_imported} / 替补 {selResult.backup_imported} / 淘汰 {selResult.eliminated_imported} · 更新研究字段 {selResult.updated_existing}（保留人工报价与备注）
                  </div>
                )}
              </section>

              <section className="sc-card">
                <div className="sc-card-head">
                  <div>
                    <h2 className="sc-card-title">脚本令牌（sourcing.agent）</h2>
                    <span className="sc-sub">供本机选品脚本与 ADB 拍立淘调用 <code>/api/sourcing/agent/*</code>；请配置环境变量 <code>XSTUDIO_URL</code> 与 <code>XSTUDIO_TOKEN</code>。</span>
                  </div>
                </div>

                <div className="sc-row">
                  <input
                    className="input"
                    placeholder="令牌名称（如：本机 Windows 选品）"
                    style={{ maxWidth: 280 }}
                    value={tokName}
                    onChange={e => setTokName(e.target.value)}
                    onKeyDown={e => e.key === 'Enter' && createAgentToken()}
                  />
                  <button type="button" className="btn btn-primary btn-sm" disabled={tokBusy} onClick={createAgentToken}>
                    <Plus />{tokBusy ? '生成中…' : '新建令牌'}
                  </button>
                </div>

                {tokPlain && (
                  <div className="sc-token-reveal">
                    <span className="sc-sub">令牌明文仅显示这一次，请立即复制保存：</span>
                    <div className="sc-row">
                      <input className="input mono" readOnly value={tokPlain} style={{ flex: 1 }} onFocus={e => e.target.select()} />
                      <button
                        type="button"
                        className="btn btn-secondary btn-sm"
                        onClick={async () => {
                          try { await navigator.clipboard.writeText(tokPlain); toast('已复制令牌', 'ok') } catch { toast('复制失败', 'error') }
                        }}
                      >
                        <Copy />复制
                      </button>
                      <button type="button" className="btn btn-ghost btn-sm" onClick={() => setTokPlain('')}>
                        已保存
                      </button>
                    </div>
                  </div>
                )}

                {tokens.length === 0 ? (
                  <span className="sc-sub">暂无 <code>sourcing.agent</code> 令牌。</span>
                ) : (
                  <div className="sc-token-list">
                    {tokens.map(t => (
                      <div key={t.id} className="sc-token-row">
                        <KeyRound size={15} />
                        <div style={{ flex: 1, minWidth: 0 }}>
                          <div className="sc-row" style={{ gap: 6 }}>
                            <strong>{t.name}</strong>
                            <span className="mono sc-sub">{t.prefix}…</span>
                            {t.revoked_at ? <Pill kind="pill-neutral" dot={false}>已吊销</Pill> : <Pill kind="pill-purple" dot={false}>生效中</Pill>}
                          </div>
                          <div className="sc-sub">
                            建于 {fmtDateTime(t.created_at)} · {t.last_used_at ? `最近使用 ${fmtDateTime(t.last_used_at)}` : '未使用'}
                          </div>
                        </div>
                        {!t.revoked_at && (
                          <button type="button" className="btn btn-ghost btn-sm" onClick={() => revokeAgentToken(t)}>
                            <Trash2 />吊销
                          </button>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </section>
            </>
          )}
        </main>
      </div>
    </>
  )
}
