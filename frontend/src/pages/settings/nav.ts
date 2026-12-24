import {
  Store,
  Tags,
  Cpu,
  ShieldCheck,
  BarChart3,
  Workflow,
  LineChart,
  ScanSearch,
  Users,
  KeyRound,
  History,
  Plug,
  Bell,
  type LucideIcon,
} from 'lucide-react'

export type CanFn = (perm: string) => boolean

export type SettingsNavItem = {
  key: string
  path: string
  label: string
  desc: string
  icon: LucideIcon
  keywords: string[]
  allow: (can: CanFn, isInternal: boolean) => boolean
}

export type SettingsNavGroup = {
  label: string
  items: SettingsNavItem[]
}

export const SETTINGS_GROUPS: SettingsNavGroup[] = [
  {
    label: '店铺与品类',
    items: [
      {
        key: 'shops',
        path: '/settings/shops',
        label: '店铺与渠道',
        desc: '集中管理店铺基本信息、店标、品牌风格、模特、默认模板、文案口吻与推广日预算',
        icon: Store,
        keywords: ['店铺', '渠道', '平台', '站点', '店标', '品牌风格', '主图比例', '详情宽度', '默认场景', '关于我们', '模特', '默认模板', '口吻', '日预算', '归档'],
        allow: can => can('admin.shops') || can('creative.template'),
      },
      {
        key: 'categories',
        path: '/settings/categories',
        label: '品类与字段',
        desc: '维护品类属性、底图视角槽位、文案规则与违禁词，新分拣和文案即时生效',
        icon: Tags,
        keywords: ['品类', '属性', '字段', '底图视角', '拍摄编号', '槽位', '文案规则', '违禁词', 'JSON'],
        allow: can => can('admin.settings'),
      },
    ],
  },
  {
    label: 'AI 引擎',
    items: [
      {
        key: 'ai',
        path: '/settings/ai',
        label: '渠道与路由',
        desc: '统一分配文本/看图与生图接口通道，管理第三方中转站和本机 Codex 连接状态',
        icon: Cpu,
        keywords: ['AI', '渠道', '中转', 'Gemini', 'OpenAI', 'Nano Banana', 'Codex', '路由', '通道', '模型', 'API Key', 'Base URL'],
        allow: can => can('admin.settings'),
      },
      {
        key: 'creative',
        path: '/settings/creative',
        label: '出图与质检规则',
        desc: '配置 AI 出图复核预设、整套过目门禁、自动重画阈值与兼容审核开关',
        icon: ShieldCheck,
        keywords: ['出图', '复核', '质检', '阈值', '预设', '整套过目', '自动通过', '重画', '校准', '抽检', '尺寸偏差', '售后回流', '审核'],
        allow: can => can('admin.settings'),
      },
      {
        key: 'ai-usage',
        path: '/settings/ai-usage',
        label: '用量与成本',
        desc: '查看月度 AI 用量报表，维护模型估算单价与新账号默认额度',
        icon: BarChart3,
        keywords: ['用量', '成本', '费用', '单价', '价格', '额度', '默认额度', '账单', '统计'],
        allow: can => can('admin.users') || can('admin.settings'),
      },
    ],
  },
  {
    label: '业务规则',
    items: [
      {
        key: 'automation',
        path: '/settings/automation',
        label: '编码与任务规则',
        desc: '配置物料编码生成规则及事件触发的任务自动分配规则',
        icon: Workflow,
        keywords: ['编码', '物料编码', '前缀', '流水号', '任务规则', '自动分配', '事件'],
        allow: can => can('admin.settings'),
      },
      {
        key: 'operations',
        path: '/settings/operations',
        label: '数据与运营规则',
        desc: '管理每日导数提醒时间、标题改动间隔、付费推广门槛与新品期天数',
        icon: LineChart,
        keywords: ['数据', '运营', '提醒时间', '导数', '改标题间隔', '推广门槛', '最低售价', '新品期'],
        allow: can => can('admin.settings'),
      },
      {
        key: 'sourcing',
        path: '/settings/sourcing',
        label: '选品规则与数据',
        desc: '配置选品工作台标题、六大品类目标占比、供应商脱敏黑名单及导入导出',
        icon: ScanSearch,
        keywords: ['选品', '品类占比', '目标占比', '脱敏', '黑名单', '上新日期', '迁移包', '导出', '导入'],
        allow: (can, isInternal) => isInternal && can('sourcing.admin'),
      },
    ],
  },
  {
    label: '团队与安全',
    items: [
      {
        key: 'users',
        path: '/settings/users',
        label: '成员与账号',
        desc: '管理登录账号、角色分配、店铺数据范围与个人月度 AI 额度',
        icon: Users,
        keywords: ['账号', '成员', '用户', '密码', '分店', '停用', '额度'],
        allow: can => can('admin.users'),
      },
      {
        key: 'roles',
        path: '/settings/roles',
        label: '角色与权限',
        desc: '维护角色数据范围与功能权限矩阵',
        icon: KeyRound,
        keywords: ['角色', '权限', '矩阵', '数据范围', '外部协作'],
        allow: can => can('admin.users'),
      },
      {
        key: 'audit',
        path: '/settings/audit',
        label: '操作日志',
        desc: '检索全站关键配置与业务写操作审计记录',
        icon: History,
        keywords: ['日志', '审计', '操作记录', 'IP', '追踪'],
        allow: can => can('admin.audit'),
      },
    ],
  },
  {
    label: '集成与系统',
    items: [
      {
        key: 'integrations',
        path: '/settings/integrations',
        label: '令牌与外部接入',
        desc: '统一管理数据采集与选品脚本令牌、商家报价页链接及采集助手说明',
        icon: Plug,
        keywords: ['令牌', 'Token', 'API', '采集助手', 'Tampermonkey', 'market.ingest', 'sourcing.agent', '报价链接', 'QUOTE_HOST', '拍立淘'],
        allow: (can, isInternal) => isInternal && (can('market.import') || can('sourcing.edit') || can('sourcing.admin')),
      },
      {
        key: 'notifications',
        path: '/settings/notifications',
        label: '推送与通知服务',
        desc: '配置系统级 Web Push 离线推送服务；个人通知偏好可在顶栏铃铛中设置',
        icon: Bell,
        keywords: ['推送', '通知', 'Web Push', 'VAPID', '离线提醒', '铃铛'],
        allow: can => can('admin.settings'),
      },
    ],
  },
]

export const ALL_SETTINGS_ITEMS: SettingsNavItem[] = SETTINGS_GROUPS.flatMap(g => g.items)

export function visibleSettingsGroups(can: CanFn, isInternal: boolean): SettingsNavGroup[] {
  return SETTINGS_GROUPS.map(g => ({
    label: g.label,
    items: g.items.filter(it => it.allow(can, isInternal)),
  })).filter(g => g.items.length > 0)
}

export function hasAnySettingsAccess(can: CanFn, isInternal: boolean): boolean {
  return ALL_SETTINGS_ITEMS.some(it => it.allow(can, isInternal))
}

export function firstSettingsPath(can: CanFn, isInternal: boolean): string | null {
  const first = ALL_SETTINGS_ITEMS.find(it => it.allow(can, isInternal))
  return first ? first.path : null
}
