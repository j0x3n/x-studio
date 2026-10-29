import { useSearchParams } from 'react-router-dom'
import { CreativeTemplates } from '../components/CreativeTemplates'
import { CreativePlans } from '../components/CreativePlans'

export function TemplateCenter() {
  const [sp, setSp] = useSearchParams()
  const mode = sp.get('mode') === 'plans' ? 'plans' : 'ai'
  const switcher = <div className="segmented">
    <button className={mode === 'ai' ? 'active' : ''} onClick={() => setSp({}, { replace: true })}>生图模板</button>
    <button className={mode === 'plans' ? 'active' : ''} onClick={() => setSp({ mode: 'plans' }, { replace: true })}>出图方案</button>
  </div>
  return mode === 'plans' ? <CreativePlans switcher={switcher} /> : <CreativeTemplates switcher={switcher} />
}
