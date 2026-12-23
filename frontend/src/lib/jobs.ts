import { useEffect, useRef, useState } from 'react'
import { api } from './api'
import type { Job } from './types'

export const jobRunning = (j?: Job | null) => !!j && (j.status === 'queued' || j.status === 'running')

// 盯一组后台任务：每 1.5 秒刷新一次，全部结束后停
export function useJobs(ids: number[]) {
  const [jobs, setJobs] = useState<Record<number, Job>>({})
  const key = ids.join(',')
  const live = useRef(jobs)
  live.current = jobs
  useEffect(() => {
    if (!key) { setJobs({}); return }
    let stop = false
    let timer = 0
    const list = key.split(',').map(Number)
    const tick = async () => {
      const todo = list.filter(id => !live.current[id] || jobRunning(live.current[id]))
      const got = await Promise.all(todo.map(id => api<{ job: Job }>(`/api/jobs/${id}`).then(r => r.job).catch(() => null)))
      if (stop) return
      const next = { ...live.current }
      got.forEach(j => { if (j) next[j.id] = j })
      setJobs(next)
      if (list.some(id => !next[id] || jobRunning(next[id]))) timer = window.setTimeout(tick, 1500)
    }
    tick()
    return () => { stop = true; clearTimeout(timer) }
  }, [key])
  return jobs
}

// 当前用户自己提交的生图类任务（排队、处理中，加上刚结束的几分钟），给全局进度条用
export type ActiveJob = {
  id: number
  kind: string
  target_type: string
  target_id: number
  status: 'queued' | 'running' | 'done' | 'failed' | 'canceled'
  progress: number
  message: string
  product_id?: number
  product_name?: string
  done?: number
  total?: number
  created_at: string
  finished_at: string
}

export const JOB_KICK = 'xs-jobs-kick' // api() 里写操作成功后派发，叫全局进度条马上刷新

export const jobLabel: Record<string, string> = {
  'products.recognize': '商品识别',
  'creative.recommend': '内容方案推荐',
  pipeline: '一键出图',
  'creative.main': 'AI 出图（主图）',
  'creative.detail': 'AI 出图（详情）',
  'creative.item': '单张出图',
  'assets.views_generate': '补底图',
  'assets.views_enhance': '高清化',
  'assets.model_generate': '模特生成',
  'assets.tryon': '试穿试戴',
  'assets.workbench': '图片处理',
  'assets.process': '图片处理',
  'props.generate': '道具生成',
  'props.views': '道具多视角',
  'props.model_suggest': '道具模型草稿',
  'props.appearance_main': '道具材质预览',
  'props.appearance_views': '道具多角度效果图',
  'scenes.plate': '定场图'
}

// 点进度条上的任务跳去哪：能定位到商品的去商品页，否则去对应的库
export function jobLink(j: ActiveJob): string {
  if (j.product_id) return `/products/${j.product_id}`
  if (j.kind === 'assets.workbench' || j.kind === 'assets.process') return '/process'
  if (j.kind === 'assets.tryon') return '/tryon'
  if (j.kind === 'assets.model_generate') return '/models'
  if (j.kind === 'props.model_suggest' && j.target_id) return `/props?model_draft=${j.target_id}`
  if ((j.kind === 'props.appearance_main' || j.kind === 'props.appearance_views') && j.target_id) return `/props?prop=${j.target_id}`
  if (j.kind.startsWith('props.')) return '/props'
  if (j.kind.startsWith('scenes.')) return '/scenes'
  if (j.kind.startsWith('creative.')) return '/creative/review'
  return ''
}

