import { PushSettings } from '../../components/PushSettings'
import { Info } from 'lucide-react'

export function NotificationsSection() {
  return (
    <div className="stack">
      <div className="settings-note">
        <Info />
        <span>
          此处配置的是<strong>服务器级离线推送服务（VAPID）</strong>及当前浏览器的推送状态。
          每种通知是否接收、桌面弹窗及免打扰时段，请点右上角<strong>铃铛图标 → 通知设置</strong>按个人账号配置。
        </span>
      </div>

      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">Web Push 离线推送服务</div>
            <div className="panel-sub">启用后，成员在 HTTPS 或 localhost 环境下可开启浏览器离线推送通知</div>
          </div>
        </div>
        <div className="panel-pad stack">
          <PushSettings allowServerSetup />
        </div>
      </section>
    </div>
  )
}
