import { Badge } from "@/components/ui/badge"
import type { TransportView } from "@/transfer/transport"

const INFO = {
  p2p: {
    label: "P2P",
    title: "Direct between the two devices; no server carries the files",
    note: "Direct connection: the file travels straight between your device and the sender's. No server carries it.",
  },
  turn: {
    label: "TURN",
    title: "Relayed through Cloudflare TURN because a direct connection failed; still end-to-end encrypted",
    note: "Relayed connection: your networks couldn't connect directly, so the file goes through Cloudflare's TURN relay. It's still end-to-end encrypted, so the relay can't read it.",
  },
  relay: {
    label: "RELAY",
    title: "Relayed through this server; still end-to-end encrypted",
    note: "Relayed connection: a direct connection wasn't possible, so the file goes through this site's relay. It's still end-to-end encrypted, so the server can't read it.",
  },
  lan: {
    label: "LAN",
    title: "Straight over your local network, no server involved",
    note: "Local connection: the file travels straight over your local network. No server involved.",
  },
} as const

type Key = keyof typeof INFO
/** The desktop app's Go core calls a direct WebRTC link "rtc". */
const keyOf = (transport: Key | "rtc"): Key => (transport === "rtc" ? "p2p" : transport)

export function TransportBadge({ transport }: { transport: Key | "rtc" }) {
  const { label, title } = INFO[keyOf(transport)]
  return (
    <Badge variant="outline" className="font-mono tracking-wider" title={title}>
      {label}
    </Badge>
  )
}

/** One plain sentence: how the file is actually getting there. */
export function TransportNote({ transport }: { transport: TransportView }) {
  return (
    <p className="text-sm leading-relaxed text-pretty text-muted-foreground">
      {INFO[keyOf(transport)].note}
    </p>
  )
}
