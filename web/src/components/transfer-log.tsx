import { useEffect, useRef } from "react"
import { useTransferLog } from "@/lib/transfer-log"

const clock = (t: number) =>
  new Date(t).toLocaleTimeString([], {
    hour12: false,
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  })

/** A small, collapsible console of what the transfer is doing: status, route, bytes, speed. */
export function TransferLog() {
  const lines = useTransferLog((s) => s.lines)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const el = box.current
    if (!el) return
    // only follow new lines when already at the bottom, so scrolling back to read is not yanked away
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 40) el.scrollTop = el.scrollHeight
  }, [lines])
  if (lines.length === 0) return null
  return (
    <details open className="w-full rounded-lg border bg-muted/30">
      <summary className="cursor-pointer px-3 py-2 font-mono text-xs text-muted-foreground select-none">
        Transfer log
      </summary>
      <div ref={box} className="max-h-40 overflow-auto border-t px-3 py-2 font-mono text-xs">
        {lines.map((l, i) => (
          <div key={i} className="break-all whitespace-pre-wrap">
            <span className="text-muted-foreground">{clock(l.t)}</span> {l.text}
          </div>
        ))}
      </div>
    </details>
  )
}
