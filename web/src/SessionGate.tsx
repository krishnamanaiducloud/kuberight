import { useState, type ReactNode, type FormEvent } from 'react'
import { Alert, Button, Card, Stack, TextField, Typography } from '@mui/material'
import { useQuery } from '@tanstack/react-query'
import { appUrl } from './basePath'
import { SessionContext, type Session } from './session'
import { api } from './api'

export function SessionGate({children}:{children: ReactNode}) {
  const enabled = !!document.querySelector('meta[name="kr-session"]')
  const [message,setMessage] = useState('')
  const [busy,setBusy] = useState(false)
  const {data,isError,refetch} = useQuery({queryKey:['session'], enabled,
    queryFn:()=>api.get<Session>('/api/session'),retry:false,refetchOnWindowFocus:true,refetchInterval:60000})
  if (!enabled) return children
  if (isError) return <Alert severity="error" action={<Button onClick={()=>void refetch()}>Retry</Button>}>Unable to check your session. Check connectivity.</Alert>
  if (!data) return <Typography role="status" sx={{p:4}}>Checking access…</Typography>
  if (data.user) return <SessionContext.Provider value={data}>{children}</SessionContext.Provider>
  async function submit(e:FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const fields=Object.fromEntries(new FormData(e.currentTarget))
    setBusy(true)
    try {await api.post('/api/session/login',fields); window.location.reload()}
    catch (err){setMessage(err instanceof Error ? err.message : 'Sign-in unavailable.');setBusy(false)}
  }
  return <Card component="main" sx={{maxWidth:440,mx:'auto',my:'12vh',p:4}}>
    <Stack spacing={2} component="form" onSubmit={submit}>
      <Typography variant="h4" component="h1">KubeRight</Typography>
      <Typography>Sign in to review workload usage and capacity.</Typography>
      {message && <Alert severity="warning">{message}</Alert>}
      {data.local && <>
        <TextField label="Username" name="username" autoComplete="username" required/>
        <TextField label="Password" name="password" type="password" autoComplete="current-password" required/>
        <TextField label="Authenticator code (if configured)" name="code" autoComplete="one-time-code" slotProps={{htmlInput:{inputMode:'numeric',maxLength:6}}}/>
        <Button variant="contained" type="submit" disabled={busy}>{busy?'Checking…':'Sign in'}</Button>
      </>}
      {data.sso && <Button href={appUrl('/api/session/sso')}>Continue with single sign-on</Button>}
    </Stack>
  </Card>
}
