import { cn } from '@/lib/utils'

/** One message of the chat drawn in a website animation. */
export function ChatBubble({ from, text, className }: { from: 'you' | 'claude'; text: string; className?: string }) {
  const you = from === 'you'
  return (
    <p
      className={cn(
        'm-0 max-w-[95%] rounded-lg border px-2 py-1 text-xs leading-snug text-foreground',
        you ? 'self-end border-border-subtle bg-muted' : 'self-start border-primary bg-background',
        className,
      )}
      data-slot="chat-message"
      data-from={from}
    >
      <span className="font-semibold">{you ? 'You' : 'Claude'}: </span>
      {text}
    </p>
  )
}
