import { useEffect, useState } from 'react'
import { creativeApi, HERO_CONCEPTS, HERO_HEADLINE_MAX, itemName, type CreativeItem, type HeroBrand, type HeroCopy, type HeroLayoutPreview, type HeroLayoutPreviews } from '../lib/creative'
import { errText } from '../lib/toast'
import { api, ApiError } from '../lib/api'
import type { Job } from '../lib/types'

export function HeroBrandPreview({ brand }: { brand: HeroBrand }) {
  const url = brand.full_url
  const [failedUrl, setFailedUrl] = useState('')
  return <div className="hero-brand-preview">
    {!!url && failedUrl !== url && <img className="hero-brand-thumb" src={url} alt="" onError={() => setFailedUrl(url)} />}
    <span className="hero-brand-info">{brand.name} <span className="mono t3">v{brand.version}</span>{(!url || failedUrl === url) && <span className="t3 fs-12"> · 店标预览不可用</span>}</span>
  </div>
}

export function HeroLayoutPanel({ item, canEdit, onApplied }: { item: CreativeItem; canEdit: boolean; onApplied: () => void }) {
  const design = item.template_snapshot?.hero_design
  const mainVisual = item.template_snapshot?.main_visual
  const marketing = design?.version === 4
  const branded = design?.version === 5 || !!design?.brand
  const frozenHeadline = item.texts.find(text => text.key === 'hero_headline')?.text || ''
  const [headlineDraft, setHeadlineDraft] = useState(frozenHeadline)
  const [width, setWidth] = useState(180)
  const [ratio, setRatio] = useState('1 / 1')
  const [previewBatch, setPreviewBatch] = useState<HeroLayoutPreviews & { copy?: HeroCopy }>()
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  const [jobId, setJobId] = useState(0)
  const [statusCheck, setStatusCheck] = useState(0)
  useEffect(() => { setHeadlineDraft(frozenHeadline); setPreviewBatch(undefined); setError(''); setBusy(''); setJobId(0) }, [item.id, frozenHeadline])
  useEffect(() => {
    if (!jobId) return
    let stopped = false
    let timer = 0
    const check = async () => {
      try {
        const { job } = await api<{ job: Job }>(`/api/jobs/${jobId}`)
        if (stopped) return
        if (job.status === 'queued' || job.status === 'running') { timer = window.setTimeout(check, 1500); return }
        setJobId(0); setBusy('')
        if (job.status === 'done') onApplied()
        else setError(job.status === 'canceled' ? '排版已取消，原图已保留。' : `排版失败：${job.message || '请重试'}`)
      } catch (e) {
        if (!stopped) setError(`状态读取失败：${errText(e)}`)
      }
    }
    check()
    return () => { stopped = true; window.clearTimeout(timer) }
  }, [jobId, statusCheck, onApplied])
  const headline = headlineDraft.trim()
  const headlineError = (marketing && !headline) || Array.from(headline).length > HERO_HEADLINE_MAX
  const marketingPreview = marketing || !!headline
  const preview = async () => {
    if (busy || headlineError) return
    const copy = headline ? { headline } : undefined
    setBusy('preview'); setError('')
    setPreviewBatch(undefined)
    try {
      const result = await creativeApi.heroLayouts(item.id, copy)
      if (copy && !result.revision) { setError('预览版本不可用，请重新预览。'); return }
      setPreviewBatch({ ...result, copy })
    }
    catch (e) { setError(errText(e)) } finally { setBusy('') }
  }
  const apply = async (candidate: HeroLayoutPreview) => {
    if (!previewBatch || busy || headlineError) return
    setBusy(candidate.key); setError('')
    try {
      const result = await creativeApi.applyHeroLayout(item.id, candidate.key, previewBatch.copy, previewBatch.revision)
      setJobId(result.job_id)
    } catch (e) {
      if (previewBatch.copy && e instanceof ApiError && e.status === 409) setPreviewBatch(undefined)
      setError(errText(e)); setBusy('')
    }
  }
  if (!item.output_url || (!design && !mainVisual)) return null
  const concept = design?.concept && HERO_CONCEPTS[design.concept]
  const previews = previewBatch?.items || []
  const facts = (previewBatch?.texts ?? (marketing ? item.texts : [])).filter(text => ['hero_category', 'hero_fact', 'hero_colors'].includes(text.key)).map(text => text.text).join(' · ')
  const previewLabel = marketingPreview
    ? previews.length ? '刷新营销排版预览' : '预览营销排版'
    : previews.length ? '刷新文字排版预览' : '预览 3 种文字排版'
  return <section className="hero-mobile-panel stack">
    <div className="row between wrap"><strong>手机预览</strong><div className="segmented"><button type="button" className={width === 180 ? 'active' : ''} onClick={() => setWidth(180)}>列表缩略图</button><button type="button" className={width === 360 ? 'active' : ''} onClick={() => setWidth(360)}>商品页主图</button></div></div>
    <div className="row wrap"><label>图片比例 <select aria-label="手机预览比例" className="input" value={ratio} onChange={e => setRatio(e.target.value)}><option value="1 / 1">方图</option><option value="3 / 4">竖图</option></select></label><span className="t3 fs-12">{width === 180 ? '180px' : '最大 360px'}</span>{concept && <span className="t3 fs-12">{branded ? '首图设计' : '首图风格'} · {concept.name}</span>}</div>
    {design?.brand && <HeroBrandPreview brand={design.brand} />}
    <div className="hero-mobile-image" style={{ width, aspectRatio: ratio }}><img src={item.output_url} alt={mainVisual ? `${itemName(item)}手机预览` : '当前首图手机预览'} /></div>
    {!mainVisual && design && !branded && canEdit && !item.superseded && (marketing || design.colors.length > 1) && <>
      <label className="form-field hero-headline-field"><span className="label">首图主标题</span>
        <input className="input" value={headlineDraft} placeholder={marketing ? undefined : `选填，最多 ${HERO_HEADLINE_MAX} 字`} disabled={!!busy} aria-invalid={headlineError || undefined} aria-describedby={headlineError ? 'hero-headline-error' : undefined}
          onChange={e => { setHeadlineDraft(e.target.value); setPreviewBatch(undefined); setError('') }} />
      </label>
      {headlineError && <span className="danger-text fs-12" id="hero-headline-error">请输入 1–{HERO_HEADLINE_MAX} 字主标题。</span>}
      {facts && <div className="fs-12 t3 hero-copy-facts">商品标签 · {facts}</div>}
      <div className="row wrap"><button type="button" className="btn btn-secondary" disabled={!!busy || headlineError} onClick={preview}>{busy === 'preview' ? '正在排版…' : previewLabel}</button><span className="t3 fs-12">沿用现有图片，不消耗生图次数。</span></div>
      {error && <div className="status-note" role="alert">{error}{jobId > 0 && <button type="button" className="link" onClick={() => { setError(''); setStatusCheck(v => v + 1) }}>刷新排版状态</button>}</div>}
      {!!previews.length && <div className="hero-layout-options">{previews.map(candidate => <div className="hero-layout-option" key={candidate.key}>
        <strong>{candidate.name}</strong><div className="hero-mobile-image" style={{ width, aspectRatio: ratio }}><img src={candidate.output_url} alt={`${candidate.name}手机预览`} /></div>
        <button type="button" className="btn btn-secondary btn-sm" disabled={!!busy} onClick={() => apply(candidate)}>{busy === candidate.key ? '正在应用…' : `应用${candidate.name}`}</button>
      </div>)}</div>}
    </>}
  </section>
}
