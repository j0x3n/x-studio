import { Navigate, useSearchParams } from 'react-router-dom'

const TAB_MAP: Record<string, string> = {
  users: '/settings/users',
  roles: '/settings/roles',
  shops: '/settings/shops',
  usage: '/settings/ai-usage',
  audit: '/settings/audit',
}

export function Admin() {
  const [params] = useSearchParams()
  const tab = params.get('tab') || ''
  return <Navigate to={TAB_MAP[tab] || '/settings'} replace />
}
