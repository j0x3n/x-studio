import { api } from './api'

export type AIProtocol = 'openai' | 'gemini'

export type AIEndpoint = {
  id: number
  name: string
  protocol: AIProtocol
  base_url: string
  has_api_key: boolean
  api_key_preview: string
  text_model: string
  vision_model: string
  image_model: string
  image_alt_model: string
  image_size: '' | '1K' | '2K' | '4K'
  reasoning_effort: '' | 'none' | 'minimal' | 'low' | 'medium' | 'high'
  enabled: boolean
  created_at: string
  updated_at: string
}

export type AIEndpointInput = {
  name: string
  protocol: AIProtocol
  base_url: string
  api_key?: string
  text_model?: string
  vision_model?: string
  image_model?: string
  image_alt_model?: string
  image_size?: '' | '1K' | '2K' | '4K'
  reasoning_effort?: '' | 'none' | 'minimal' | 'low' | 'medium' | 'high'
  enabled?: boolean
}

export type EnvAISummary = {
  configured: boolean
  base_url: string
  text_model: string
  vision_model: string
  image_model: string
}

export type AIEndpointTestResult = {
  ok: boolean
  message: string
  latency_ms: number
  models?: string[]
  image_size?: string
}

export type AIEndpointPreset = {
  key: string
  label: string
  desc: string
  values: Omit<AIEndpointInput, 'api_key' | 'enabled'>
}

export const AI_ENDPOINT_PRESETS: AIEndpointPreset[] = [
  {
    key: 'gemini-official',
    label: 'Google Gemini 官方（Nano Banana 3）',
    desc: '直连 Google generativelanguage.googleapis.com，使用 x-goog-api-key',
    values: {
      name: 'Gemini 官方（Banana 3）',
      protocol: 'gemini',
      base_url: 'https://generativelanguage.googleapis.com',
      text_model: 'gemini-2.5-pro',
      vision_model: 'gemini-2.5-pro',
      image_model: 'gemini-nano-banana-3',
      image_alt_model: 'gemini-3-pro-image',
      image_size: '2K',
      reasoning_effort: '',
    },
  },
  {
    key: 'gemini-relay',
    label: '中转站 · Gemini 原生（Nano Banana 3）',
    desc: '走第三方中转站的 /v1beta/models/...:generateContent 原生接口',
    values: {
      name: '中转站 Gemini（Banana 3）',
      protocol: 'gemini',
      base_url: '',
      text_model: 'gemini-2.5-pro',
      vision_model: 'gemini-2.5-pro',
      image_model: 'gemini-nano-banana-3',
      image_alt_model: 'gemini-3-pro-image',
      image_size: '2K',
      reasoning_effort: '',
    },
  },
  {
    key: 'openai-official',
    label: 'OpenAI 官方',
    desc: '直连 OpenAI 官方接口（/v1/chat/completions 与 /v1/images/*）',
    values: {
      name: 'OpenAI 官方',
      protocol: 'openai',
      base_url: 'https://api.openai.com/v1',
      text_model: 'gpt-5.4',
      vision_model: 'gpt-5.4',
      image_model: 'gpt-image-1',
      image_alt_model: '',
      image_size: '',
      reasoning_effort: '',
    },
  },
  {
    key: 'openai-relay',
    label: '第三方中转站（OpenAI 兼容）',
    desc: '兼容 New-API / One-API / SubAPI 等 OpenAI 格式中转站',
    values: {
      name: '第三方中转站',
      protocol: 'openai',
      base_url: '',
      text_model: '',
      vision_model: '',
      image_model: '',
      image_alt_model: '',
      image_size: '',
      reasoning_effort: '',
    },
  },
]

export const GEMINI_IMAGE_MODELS = [
  { id: 'gemini-nano-banana-3', label: 'Nano Banana 3' },
  { id: 'gemini-3-pro-image', label: 'Nano Banana Pro' },
  { id: 'gemini-nano-banana-2.1', label: 'Nano Banana 2.1' },
  { id: 'gemini-3.1-flash-image', label: 'Nano Banana 2' },
  { id: 'gemini-2.5-flash-image', label: 'Gemini 2.5 Flash Image' },
]

export const GEMINI_TEXT_MODELS = [
  'gemini-2.5-pro',
  'gemini-2.5-flash',
  'gemini-3-pro-preview',
  'gemini-3-flash-preview',
]

export const OPENAI_IMAGE_MODELS = [
  { id: 'gpt-image-1', label: 'gpt-image-1' },
  { id: 'gpt-image-2.5-sunburst', label: 'gpt-image-2.5-sunburst' },
  { id: 'gpt-image-2.5-flare', label: 'gpt-image-2.5-flare' },
  { id: 'gemini-nano-banana-3', label: 'Banana 3（中转）' },
]

export const OPENAI_TEXT_MODELS = [
  'gpt-5.4',
  'gpt-4.1',
  'gpt-4o',
  'claude-sonnet-4-6',
  'deepseek-chat',
]

export const aiEndpointsApi = {
  list: () => api<{ items: AIEndpoint[]; env: EnvAISummary }>('/api/ai-endpoints'),
  create: (body: AIEndpointInput) => api<{ item: AIEndpoint }>('/api/ai-endpoints', { body }),
  patch: (id: number, body: Partial<AIEndpointInput>) => api<{ item: AIEndpoint }>(`/api/ai-endpoints/${id}`, { method: 'PATCH', body }),
  remove: (id: number) => api<{ deleted: boolean }>(`/api/ai-endpoints/${id}`, { method: 'DELETE' }),
  test: (body: Partial<AIEndpointInput> & { id?: number; mode?: 'ping' | 'image' }) =>
    api<AIEndpointTestResult>('/api/ai-endpoints/test', { body }),
}
