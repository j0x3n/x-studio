import { api, qs, type Page } from './api'

export const BLOCK_KINDS = { care: '保养', service: '发货与售后', about: '关于我们', authenticity: '鉴别说明' }
export type BlockKind = keyof typeof BLOCK_KINDS
export type CopyBlock = { id: number; shop_id: number | null; kind: BlockKind; name: string; title: string; body: string; categories: string[]; version: number; archived: boolean; created_at: string; updated_at: string }
export type CopyBlockInput = Pick<CopyBlock, 'shop_id' | 'kind' | 'name' | 'title' | 'body' | 'categories'>
export const blockApi = {
  list: (filter: { kind?: string; shop_id?: number; archived?: boolean; q?: string; page?: number } = {}) => api<Page<CopyBlock>>('/api/copy-blocks' + qs({ ...filter, archived: filter.archived ? 1 : undefined, page_size: 200 })),
  get: (id: number) => api<{ block: CopyBlock }>(`/api/copy-blocks/${id}`).then(r => r.block),
  create: (body: CopyBlockInput) => api<{ block: CopyBlock }>('/api/copy-blocks', { body }).then(r => r.block),
  patch: (id: number, version: number, body: Partial<CopyBlockInput> & { archived?: boolean }) => api<{ block: CopyBlock }>(`/api/copy-blocks/${id}`, { method: 'PATCH', body: { ...body, version } }).then(r => r.block)
}

export async function allCopyBlocks() {
  const first = await blockApi.list()
  const items = [...first.items]
  for (let page = 2; items.length < first.total; page++) {
    const next = await blockApi.list({ page })
    if (!next.items.length) break
    items.push(...next.items)
  }
  return items
}
