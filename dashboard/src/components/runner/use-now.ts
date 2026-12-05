import { useEffect, useState } from 'react'

// useNow is the time in ms, renewed every step ms, for elapsed-time labels.
// It only re-renders; it reads nothing.
export function useNow(step = 60_000): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), step)
    return () => clearInterval(id)
  }, [step])
  return now
}
