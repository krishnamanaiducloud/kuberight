import { useState } from 'react'
import { Accordion, AccordionDetails, AccordionSummary, Alert, Box, Button, TextField, Typography } from '@mui/material'
import ExpandMore from '@mui/icons-material/ExpandMore'
import type { SavingsSummary } from '../api'
import { formatCurrency } from '../format'

const labels = {
  cores: 'Change in vCPU', memory: 'Change in GiB', disk: 'Change in storage GiB', network: 'Change in transfer GiB',
  cpuRate: 'Rate per vCPU-hour', memoryRate: 'Rate per GiB-hour', diskRate: 'Storage per GiB-month', networkRate: 'Transfer per GiB',
  hours: 'Hours per month',
}
type Field = keyof typeof labels
export function PricingScenario({summary}:{summary:SavingsSummary}){
  const initial = {
    cores:'0', memory:'0', disk:'0', network:'0', cpuRate:String(summary.cpuCoreHour || ''),
    memoryRate:String(summary.memoryGiBHour || ''), diskRate:'0', networkRate:'0', hours:String(summary.hoursPerMonth ?? 730),
  }
  const [inputs,setInputs]=useState(initial)
  const keys=Object.keys(labels) as Field[]
  const num=(k:Field)=>Number(inputs[k])
  const total = (num('cores')*num('cpuRate') + num('memory')*num('memoryRate'))*num('hours') +
    num('disk')*num('diskRate') + num('network')*num('networkRate')
  const invalid = keys.some(k=>inputs[k].trim()==='' || !Number.isFinite(num(k)) || (k.endsWith('Rate') && num(k)<0)) ||
    !Number.isInteger(num('hours')) || num('hours')<1 || num('hours')>744 || !Number.isFinite(total)
  return <Accordion disableGutters sx={{mt:2}}>
    <AccordionSummary expandIcon={<ExpandMore/>}><Typography sx={{fontWeight:700}}>Compare monthly cost scenarios · {summary.currency}</Typography></AccordionSummary>
    <AccordionDetails>
      <Typography variant="body2">Enter the amounts you expect to remove across all replicas. Use negative amounts for increases. Rates start with your configured fallback prices. Enter your own contract rates for storage and transfer.</Typography>
      <Box sx={{display:'grid',gridTemplateColumns:'repeat(auto-fit,minmax(min(100%,210px),1fr))',gap:2,my:2}}>
        {keys.map(k=><TextField key={k} label={labels[k]} size="small" type="number" value={inputs[k]} onChange={e=>setInputs({...inputs,[k]:e.target.value})} slotProps={{htmlInput:{step:k==='hours'?1:'any'}}}/>)}
      </Box>
      {invalid ? <Alert severity="warning">Fill every field, use nonnegative rates and choose 1–744 whole hours.</Alert> :
        <Typography role="status" variant="h6">Estimated monthly {total<0?'increase':'reduction'} · {formatCurrency(Math.abs(total),summary.currency)}</Typography>}
      <Typography variant="body2">This scenario stays in your browser. It leaves recommendations and billing unchanged.</Typography>
      <Button onClick={()=>setInputs(initial)}>Reset scenario</Button>
    </AccordionDetails>
  </Accordion>
}
