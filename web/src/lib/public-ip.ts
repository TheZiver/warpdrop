/** The address of a server-reflexive ICE candidate: the public IP a direct peer would see. */
export function srflxAddress(candidate: string): string | undefined {
  if (!/ typ srflx(?: |$)/.test(candidate)) return
  return candidate.split(" ")[4]?.replace(/^::ffff:/, "")
}

export interface PublicAddress {
  ips: string[]
  /** ISO 3166-1 alpha-2 code, when the server sits behind a geolocating edge (Cloudflare). */
  country?: string
}

/**
 * What another device sees when it connects directly: the browser asks STUN for its public
 * address. The server's view is the fallback (and supplies the country).
 */
export async function publicAddress(signal?: AbortSignal): Promise<PublicAddress> {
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

  let server: { ip?: string; country?: string } | null = null
  try {
    server = (await fetch("/api/ip", { cache: "no-store", signal }).then((r) => r.json())) as {
      ip?: string
      country?: string
    }
  } catch {
    // the country is a nice-to-have; the IP above still stands
  }
  const serverIP =
    server?.ip && server.ip !== "::1" && server.ip !== "127.0.0.1" ? server.ip : ""
  const ips = found.size > 0 ? [...found] : serverIP ? [serverIP] : []
  return { ips, country: server?.country || undefined }
}
