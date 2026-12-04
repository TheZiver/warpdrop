/** The address of a server-reflexive ICE candidate: the public IP a direct peer would see. */
export function srflxAddress(candidate: string): string | undefined {
  if (!/ typ srflx(?: |$)/.test(candidate)) return
  return candidate.split(" ")[4]?.replace(/^::ffff:/, "")
}

/**
 * What another device sees when it connects directly: the browser asks STUN for its public
 * address. Falls back to the server's view of the connection (which is loopback on localhost).
 */
export async function publicIPs(signal?: AbortSignal): Promise<string[]> {
  const found = new Set<string>()
  let pc: RTCPeerConnection | undefined
  try {
    const cfg = (await fetch("/api/config", { signal }).then((r) => r.json())) as {
      iceServers?: RTCIceServer[]
    }
    const urls = (cfg.iceServers ?? [])
      .flatMap((s) => (Array.isArray(s.urls) ? s.urls : [s.urls]))
      .filter((u) => /^stuns?:/i.test(u))
    if (urls.length > 0) {
      pc = new RTCPeerConnection({ iceServers: [{ urls }] })
      const gathered = new Promise<void>((resolve) => {
        const timer = setTimeout(resolve, 3000)
        const finish = () => {
          clearTimeout(timer)
          resolve()
        }
        pc!.onicecandidate = (e) => {
          if (!e.candidate) return finish()
          const ip = srflxAddress(e.candidate.candidate)
          if (ip) found.add(ip)
        }
        if (signal?.aborted) finish()
        else signal?.addEventListener("abort", finish, { once: true })
      })
      pc.createDataChannel("ip")
      await pc.setLocalDescription(await pc.createOffer())
      await gathered
    }
  } catch {
    // WebRTC or the config fetch failed; the server's view below still works
  } finally {
    pc?.close()
  }
  if (found.size > 0) return [...found]
  try {
    const d = (await fetch("/api/ip", { cache: "no-store", signal }).then((r) => r.json())) as {
      ip?: string
    }
    // loopback is not what another device would see
    return d.ip && d.ip !== "::1" && d.ip !== "127.0.0.1" ? [d.ip] : []
  } catch {
    return []
  }
}
