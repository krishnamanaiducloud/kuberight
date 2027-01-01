import {render,screen,fireEvent} from '@testing-library/react'
import {PricingScenario} from './PricingScenario'
import type {SavingsSummary} from '../api'
import {formatCurrency} from '../format'
it('separates cost direction, storage, traffic and whole-hour boundaries',()=>{
  render(<PricingScenario summary={{currency:'USD',cpuCoreHour:0.05,memoryGiBHour:0.01,hoursPerMonth:720} as SavingsSummary}/>)
  fireEvent.click(screen.getByText(/Compare monthly/))
  const set=(field:string,value:string)=>fireEvent.change(screen.getByLabelText(field),{target:{value}})
  set('Change in vCPU','1');set('Change in GiB','2');set('Change in storage GiB','50');set('Storage per GiB-month','0.10');set('Change in transfer GiB','20');set('Transfer per GiB','0.05')
  expect(screen.getByText(/Estimated monthly reduction/)).toHaveTextContent('56.40')
  set('Change in vCPU','-1')
  expect(screen.getByText(/Estimated monthly increase/)).toHaveTextContent('15.60')
  set('Hours per month','745');expect(screen.getByText(/whole hours/)).toBeVisible()
  expect(formatCurrency(123.4567,'KWD')).toContain('123.457')
  expect(formatCurrency(123.4567,'JPY')).not.toContain('.')
})
