import { createContext, useContext, useEffect } from 'react'
import { Save, RotateCcw } from 'lucide-react'

type DirtyGuardValue = {
  isDirty: boolean
  setDirty: (dirty: boolean) => void
  confirmLeave: () => boolean
  guardNavigate: (to: string) => void
}

const noopGuard: DirtyGuardValue = {
  isDirty: false,
  setDirty: () => {},
  confirmLeave: () => true,
  guardNavigate: () => {},
}

export const DirtyGuardContext = createContext<DirtyGuardValue>(noopGuard)

export function useDirtyGuard() {
  return useContext(DirtyGuardContext)
}

type DirtyBarProps = {
  dirty: boolean
  saving?: boolean
  disabled?: boolean
  label?: string
  saveLabel?: string
  resetLabel?: string
  onSave: () => void | Promise<void>
  onReset: () => void
}

export function DirtyBar({
  dirty,
  saving = false,
  disabled = false,
  label = '有未保存的更改',
  saveLabel = '保存更改',
  resetLabel = '放弃修改',
  onSave,
  onReset,
}: DirtyBarProps) {
  const { setDirty } = useDirtyGuard()

  useEffect(() => {
    setDirty(dirty)
    return () => setDirty(false)
  }, [dirty, setDirty])

  if (!dirty) return null

  return (
    <div className="settings-dirty-bar" role="region" aria-label="未保存提示">
      <span className="settings-dirty-dot" aria-hidden="true" />
      <span className="settings-dirty-text">{label}</span>
      <span className="grow" />
      <button type="button" className="btn btn-ghost btn-sm" disabled={saving} onClick={onReset}>
        <RotateCcw />{resetLabel}
      </button>
      <button type="button" className="btn btn-primary btn-sm" disabled={saving || disabled} onClick={() => void onSave()}>
        <Save />{saving ? '保存中…' : saveLabel}
      </button>
    </div>
  )
}
