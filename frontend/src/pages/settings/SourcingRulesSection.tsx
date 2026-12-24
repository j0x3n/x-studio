import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { ChevronRight, Copy, Download, ExternalLink, RefreshCw, Upload } from 'lucide-react'
import { useToast, errText } from '../../lib/toast'
import {
  CATEGORIES,
  getSettings,
  importBundle,
  importSelection,
  localTodayISO,
  patchSettings,
  type BundleImportReport,
  type SelectionImportResult,
} from '../../lib/sourcing'
import { Field, Loading, Pill } from '../../components/ui'
import { DirtyBar } from './DirtyBar'

type SourcingDraft = {
  title: string
  lastLaunchDate: string
  targets: Record<string, string>
  blacklistText: string
}

export function SourcingRulesSection() {
  const toast = useToast()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [quoteHost, setQuoteHost] = useState('')
  const [quoteUrl, setQuoteUrl] = useState('')

  const [base, setBase] = useState<SourcingDraft>({ title: '', lastLaunchDate: '', targets: {}, blacklistText: '' })
  const [form, setForm] = useState<SourcingDraft>({ title: '', lastLaunchDate: '', targets: {}, blacklistText: '' })

  const [importingBundle, setImportingBundle] = useState(false)
  const [bundleReport, setBundleReport] = useState<BundleImportReport | null>(null)
  const [bundleErr, setBundleErr] = useState('')

  const [importingSel, setImportingSel] = useState(false)
  const [selResult, setSelResult] = useState<SelectionImportResult | null>(null)
  const [selErr, setSelErr] = useState('')

  const bundleRef = useRef<HTMLInputElement>(null)
  const selRef = useRef<HTMLInputElement>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const resp = await getSettings()
      const s = resp.settings
      setQuoteHost(resp.quote_host)
      setQuoteUrl(resp.quote_url)
      const pctMap: Record<string, string> = {}
      const keys = new Set([...CATEGORIES, ...Object.keys(s.category_targets || {})])
      for (const k of keys) {
        pctMap[k] = String(Math.round((s.category_targets?.[k] ?? 0) * 1000) / 10)
      }
      const next: SourcingDraft = {
        title: s.title,
        lastLaunchDate: s.last_launch_date || '',
        targets: pctMap,
        blacklistText: (s.leak_blacklist || []).join('\n'),
      }
      setBase(next)
      setForm(next)
    } catch (e) {
      setError(errText(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => { void load() }, [load])

  const targetKeys = Object.keys(form.targets)
  const targetSumPct = Math.round(targetKeys.reduce((acc, k) => acc + (Number(form.targets[k]) || 0), 0) * 10) / 10
  const targetValid = Math.abs(targetSumPct - 100) <= 1
  const dirty = JSON.stringify(form) !== JSON.stringify(base)

  const save = async () => {
    if (!targetValid) {
      toast('品类目标占比合计必须等于 100%', 'error')
      return
    }
    setSaving(true)
    try {
      const category_targets: Record<string, number> = {}
      for (const k of targetKeys) {
        category_targets[k] = Number(form.targets[k] || 0) / 100
      }
      const leak_blacklist = form.blacklistText.split(/\r?\n/).map(s => s.trim()).filter(Boolean)
      await patchSettings({
        title: form.title.trim(),
        last_launch_date: form.lastLaunchDate.trim(),
        category_targets,
        leak_blacklist,
      })
      setBase(form)
      toast('选品设置已保存', 'ok')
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

  if (loading) return <Loading />

  return (
    <div className="stack">
      {error && (
        <div className="settings-shortcut-row">
          <span className="danger-text fs-13">加载失败：{error}</span>
          <button type="button" className="btn btn-secondary btn-sm" onClick={load}><RefreshCw />重试</button>
        </div>
      )}

      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">基础信息与品类目标占比</div>
            <div className="panel-sub">控制选品工作台标题、上新提醒基准日期及六大品类的结构目标</div>
          </div>
          <Pill kind={targetValid ? 'pill-success' : 'pill-danger'} dot={false}>
            占比合计 {targetSumPct}%
          </Pill>
        </div>
        <div className="panel-pad stack">
          <div className="form-row">
            <Field label="工作台标题">
              <input
                className="input"
                value={form.title}
                onChange={e => setForm(prev => ({ ...prev, title: e.target.value }))}
              />
            </Field>
            <Field label="最近上新日期（手动记录）" hint="用于总览「距上次上新」提醒，与商品库已上架时间取较晚者；留空仅看商品库">
              <div className="row" style={{ gap: 6, flexWrap: 'wrap' }}>
                <input
                  className="input"
                  type="date"
                  max={localTodayISO()}
                  style={{ width: 160 }}
                  value={form.lastLaunchDate}
                  onChange={e => setForm(prev => ({ ...prev, lastLaunchDate: e.target.value }))}
                />
                <button type="button" className="btn btn-secondary btn-sm" onClick={() => setForm(prev => ({ ...prev, lastLaunchDate: localTodayISO() }))}>
                  设为今天
                </button>
                {form.lastLaunchDate && (
                  <button type="button" className="btn btn-ghost btn-sm" onClick={() => setForm(prev => ({ ...prev, lastLaunchDate: '' }))}>
                    清空
                  </button>
                )}
              </div>
            </Field>
          </div>

          <div className="settings-divider" />

          <div>
            <div className="eyebrow" style={{ marginBottom: 8 }}>六大品类目标占比（%）</div>
            <div className="sc-target-grid-3">
              {targetKeys.map(k => (
                <Field key={k} label={k}>
                  <input
                    className="input mono"
                    type="number"
                    step="0.1"
                    inputMode="decimal"
                    value={form.targets[k]}
                    onChange={e => setForm(prev => ({ ...prev, targets: { ...prev.targets, [k]: e.target.value } }))}
                  />
                </Field>
              ))}
            </div>
            {!targetValid && <div className="danger-text fs-12" style={{ marginTop: 6 }}>占比合计必须等于 100% 才可保存。</div>}
          </div>
        </div>
      </section>

      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">供应商脱敏黑名单</div>
            <div className="panel-sub">每行一个词，大小写不敏感；命中时从商家报价页规格说明中删除。纯英文词按字母边界匹配，避免误伤 diameter 等单词内部</div>
          </div>
        </div>
        <div className="panel-pad">
          <textarea
            className="textarea mono"
            rows={7}
            value={form.blacklistText}
            onChange={e => setForm(prev => ({ ...prev, blacklistText: e.target.value }))}
          />
        </div>
      </section>

      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">外部接入与脚本令牌</div>
            <div className="panel-sub">商家报价页与 `sourcing.agent` 脚本令牌已统一收口至「令牌与外部接入」</div>
          </div>
          <Link className="btn btn-secondary btn-sm" to="/settings/integrations?scope=sourcing.agent">
            管理脚本令牌<ExternalLink />
          </Link>
        </div>
        <div className="panel-pad stack">
          {quoteUrl ? (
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
              <div className="fs-12 t3">当前 Host：{quoteHost}。已按配置免口令直达，仅展示在选且未跳过的白名单字段及脱敏规格。</div>
            </>
          ) : (
            <div className="fs-12 t3">尚未配置环境变量 <code>QUOTE_HOST</code>，商家端入口未启用。</div>
          )}
        </div>
      </section>

      <details className="panel settings-collapse">
        <summary>
          <ChevronRight className="collapse-chevron" />
          <div className="collapse-titles">
            <div className="panel-title">数据导出与历史迁移导入</div>
            <div className="panel-sub">导出 CSV / Markdown / JSON 备份，或导入迁移包 (.zip) 与选品 JSON</div>
          </div>
        </summary>
        <div className="settings-collapse-body">
          <div className="row" style={{ gap: 8, flexWrap: 'wrap' }}>
            <a className="btn btn-secondary btn-sm" href="/api/sourcing/export/csv" download="sourcing_list.csv"><Download />导出 CSV</a>
            <a className="btn btn-secondary btn-sm" href="/api/sourcing/export/md" download="sourcing_list.md"><Download />导出 Markdown</a>
            <a className="btn btn-secondary btn-sm" href="/api/sourcing/export/json" download="sourcing_backup.json"><Download />导出 JSON</a>
          </div>
          <div className="settings-divider" />
          <div className="row" style={{ gap: 8, flexWrap: 'wrap' }}>
            <input
              ref={bundleRef}
              type="file"
              accept=".zip,application/zip"
              hidden
              onChange={e => { void onBundleFile(e.target.files?.[0]); e.target.value = '' }}
            />
            <button type="button" className="btn btn-secondary btn-sm" disabled={importingBundle} onClick={() => bundleRef.current?.click()}>
              <Upload />{importingBundle ? '导入对账中…' : '导入迁移包 (.zip)'}
            </button>
            <input
              ref={selRef}
              type="file"
              accept=".json,application/json"
              hidden
              onChange={e => { void onSelectionFile(e.target.files?.[0]); e.target.value = '' }}
            />
            <button type="button" className="btn btn-secondary btn-sm" disabled={importingSel} onClick={() => selRef.current?.click()}>
              <Upload />{importingSel ? '导入中…' : '导入选品 JSON'}
            </button>
          </div>

          {bundleErr && <div className="import-report err">迁移包导入失败：{bundleErr}</div>}
          {bundleReport && (
            <div className={'import-report' + (bundleReport.reconciled ? '' : ' err')}>
              对账状态：{bundleReport.reconciled ? '通过' : '存在差异'} · 新增 {bundleReport.items_inserted} / 更新 {bundleReport.items_updated} / 跳过 {bundleReport.items_skipped} ·
              主推 {bundleReport.main_count} / 替补 {bundleReport.backup_count} / 淘汰 {bundleReport.eliminated_count} / P0 {bundleReport.p0_active_count} ·
              商家报价 {bundleReport.supplier_quoted} / 链接 {bundleReport.links_count} / 图片 {bundleReport.media_count} / 备注 {bundleReport.notes_count}
            </div>
          )}
          {selErr && <div className="import-report err">选品 JSON 导入失败：{selErr}</div>}
          {selResult && (
            <div className="import-report">
              导入完成：新增主推 {selResult.main_imported} / 替补 {selResult.backup_imported} / 淘汰 {selResult.eliminated_imported} · 更新研究字段 {selResult.updated_existing}（保留人工报价与备注）
            </div>
          )}
        </div>
      </details>

      <DirtyBar
        dirty={dirty}
        saving={saving}
        disabled={!targetValid}
        saveLabel="保存选品设置"
        onSave={save}
        onReset={() => setForm(base)}
      />
    </div>
  )
}
