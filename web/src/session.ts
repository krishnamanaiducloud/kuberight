import { createContext } from 'react'

export type Session = { user: string; role: string; protected: boolean; demo: boolean; sso: boolean; local: boolean }
export const SessionContext = createContext<Session | undefined>(undefined)
