import { useEffect, useState } from 'react'
import { Check, Sparkles } from 'lucide-react'
import { api } from '../lib/api'
import { useAuth } from '../lib/auth'
import { errText, useToast } from '../lib/toast'
import { useCodeName } from '../lib/categories'
import type { Product } from '../lib/types'
import { viewsApi, type ProductViews, type ViewAsset } from '../lib/views'
import { Drawer, Field, Pill } from './ui'
import { useLightbox } from './Lightbox'

// 参考图是商品身份的依据，槽位只是可选的整理方式。
export function ProductImageSources({ product, data, running, onJob, onChange }: {
  product: Product; data: ProductViews; running: boolean; onJob: (id: number) => void; onChange: () => void
}) {
  const { can } = useAuth()
  const toast = useToast()
  const lightbox = useLightbox()
  const codeName = useCodeName()
  const edit = can('product.edit')
  const [brief, setBrief] = useState(String(product.info.image_brief || ''))
  const [ids, setIds] = useState<number[]>((product.info.image_reference_ids as number[]) || [])
  const [busy, setBusy] = useState(false)
  const [open, setOpen] = useState(false)
  const [codes, setCodes] = useState<string[]>([])
  const [note, setNote] = useState('')
  const [size, setSize] = useState('1024x1024')
  const storedIds = JSON.stringify(product.info.image_reference_ids || [])
  useEffect(() => { setBrief(String(product.info.image_brief || '')); setIds(JSON.parse(storedIds)) }, [product.id, product.info.image_brief, storedIds])
  const dirty = brief.trim() !== String(product.info.image_brief || '') || JSON.stringify(ids) !== storedIds
  const seen = new Set<number>()
  const photos = [...data.views.flatMap(v => v.current ? [v.current] : []), ...data.unassigned, ...data.others].filter(a => {
    const source = a.source_override || a.source
    if (seen.has(a.id) || source === 'ai_generated' || source === 'ai_edited' || a.enhance_check?.pending || (source === 'ai_enhanced' && a.enhance_check?.verdict !== 'pass')) return false
    seen.add(a.id); return true
  })
  const options = [...data.views.filter(v => !/^[CDF]/.test(v.code)).map(v => ({ code: v.code, name: v.name })), { code: 'G1', name: '自定义商品图' }]
  const save = async () => {
    if (dirty) await api(`/api/products/${product.id}`, { method: 'PATCH', body: { info: { ...product.info, image_brief: brief.trim(), image_reference_ids: ids } } })
  }
  const saveClick = async () => {
    setBusy(true)
    try { await save(); toast('已保存，补图和整套出图都会使用这些依据', 'ok'); onChange() } catch (e) { toast(errText(e), 'error') } finally { setBusy(false) }
  }
  const toggle = (id: number) => {
    if (ids.includes(id)) setIds(ids.filter(v => v !== id))
    else if (ids.length < 3) setIds([...ids, id])
    else toast('最多选 3 张参考图；优先选能看清目标款的照片', 'error')
  }
  const generate = async () => {
    setBusy(true)
    try {
      await save()
      const r = await viewsApi.generate(product.id, codes, note.trim(), size)
      onJob(r.job_id); onChange(); setOpen(false)
      toast(`已提交 ${codes.length} 张补图，原图会保留`, 'ok')
    } catch (e) { toast(errText(e), 'error') } finally { setBusy(false) }
  }
  const show = (a: ViewAsset) => lightbox([{ src: a.url, title: a.orig_name || codeName(a.code, product.category_id), download: '' }], 0)
  return <>
    <section className="panel">
      <div className="panel-head">
        <div className="titles"><div className="panel-title inline">出图依据<Pill kind={data.ready ? 'pill-success' : 'pill-neutral'}>{data.ready ? '可以开始' : '先上传一张原图'}</Pill></div><div className="panel-sub">一张货源图也能开始，不限拍摄角度。实拍越多，商品还原越准确。</div></div>
        {edit && <button className="btn btn-secondary btn-sm" disabled={!dirty || busy || running} onClick={saveClick}><Check />保存说明</button>}
        {can('asset.process') && can('asset.upload') && <button className="btn btn-primary btn-sm" disabled={!photos.length || busy || running} onClick={() => { setCodes([options.find(v => v.code === 'B2')?.code || options[0].code]); setOpen(true) }}><Sparkles />根据已有图补图</button>}
      </div>
      <div className="panel-pad stack" style={{ gap: 10 }}>
        <Field label="这次做哪一款 / 哪个颜色" hint="照片里有多个商品时，说明位置、颜色、数量；可补充背面、扣头、材质和尺寸。保存后整套出图也会沿用。">
          <textarea className="input" rows={2} maxLength={4000} readOnly={!edit} value={brief} onChange={e => setBrief(e.target.value)} placeholder="例如：只做图中白色这一条手链（或第二张最右侧白色这一对耳钉），第一张是同款近照；保留银扣结构。或：保留原有三色，做多色合集。日用品也可直接描述目标商品。" />
        </Field>
        {photos.length > 0 && <>
          <div className="row fs-12 views-source-tools"><span className="t3">参考原图 · {ids.length ? `已指定 ${ids.length} 张，按选择顺序使用` : '自动从已有实拍选图，无需先分槽位'}</span><span className="grow" />{edit && ids.length > 0 && <button className="btn btn-ghost btn-sm" disabled={busy || running} onClick={() => setIds([])}>恢复自动选图</button>}</div>
          <div className="views-sources">{photos.map(a => <div className={'views-source' + (ids.includes(a.id) ? ' on' : '')} key={a.id}>
            <button className="zoomable" type="button" onClick={() => show(a)}><img src={a.url + '?w=240'} alt={a.orig_name} /></button>
            <label className="fs-12"><input type="checkbox" className="check" disabled={!edit || busy || running} checked={ids.includes(a.id)} onChange={() => toggle(a.id)} /><span className="ellipsis">{ids.includes(a.id) ? `参考 ${ids.indexOf(a.id) + 1} · ` : ''}{a.code ? codeName(a.code, product.category_id) : a.orig_name}</span></label>
          </div>)}</div>
          {ids.some(id => !photos.some(a => a.id === id)) && <div className="fs-12 views-issue">部分选中的原图已不在当前素材中，请恢复自动选图或重新选择。</div>}
        </>}
      </div>
    </section>
    {open && <Drawer title="根据已有图补充商品图" width={520} onClose={() => !busy && setOpen(false)} foot={<><button className="btn btn-secondary" disabled={busy} onClick={() => setOpen(false)}>取消</button><button className="btn btn-primary" disabled={busy || !codes.length || (codes.includes('G1') && !note.trim())} onClick={generate}><Sparkles />{busy ? '提交中…' : `生成 ${codes.length} 张`}</button></>}>
      <div className="stack">
        <div className="fs-12 t2">使用{ids.length ? `已指定的 ${ids.length} 张` : '已有'}原图和出图说明。每个选中的视角生成一张，做好后在「AI 补图」中核对。</div>
        <Field label="需要补哪些图"><div className="views-targets">{options.map(v => <label className="row fs-13" key={v.code}><input type="checkbox" className="check" checked={codes.includes(v.code)} disabled={busy || (!codes.includes(v.code) && codes.length >= 6)} onChange={e => setCodes(e.target.checked ? [...codes, v.code] : codes.filter(c => c !== v.code))} />{v.name}</label>)}</div></Field>
        <Field label="补充要求" hint="自定义商品图时必填；其他视角可补充取景或已知结构。"><textarea className="input" rows={4} maxLength={4000} value={note} onChange={e => setNote(e.target.value)} placeholder="例如：放大主体表面光泽；背面为龙虾扣加延长链（或直针耳堵）。或：只取左侧蓝色水杯，生成侧面和杯盖结构图。" /></Field>
        <Field label="图片比例"><select className="input" value={size} onChange={e => setSize(e.target.value)}><option value="1024x1024">方图 1:1</option><option value="1024x1536">竖图 2:3</option><option value="1536x1024">横图 3:2</option></select></Field>
        <div className="fs-12 t3">近景和微距以可见区域为依据；没拍到的背面、扣头等会结合描述推测。补图始终标为 AI，不替代原图或实物核对。尺寸测量、真假和包装证据仍使用对应实拍。</div>
      </div>
    </Drawer>}
  </>
}
