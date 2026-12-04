import { Badge } from "@/components/ui/badge"

const TEXT = {
  p2p: ["P2P", "Direct between the two devices; no server carries the files"],
  turn: [
    "TURN",
    "Relayed through Cloudflare TURN because a direct connection failed; still end-to-end encrypted",
  ],
  relay: ["RELAY", "Relayed through this server; still end-to-end encrypted"],
  lan: ["LAN", "Straight over your local network, no server involved"],
} as const

/** The desktop app's Go core calls a direct WebRTC link "rtc". */
export function TransportBadge({ transport }: { transport: keyof typeof TEXT | "rtc" }) {
  const [label, title] = TEXT[transport === "rtc" ? "p2p" : transport]
  return (
    <Badge variant="outline" className="font-mono tracking-wider" title={title}>
      {label}
    </Badge>
  )
}
