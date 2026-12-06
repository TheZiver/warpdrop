import { fetchConfig } from "@/transfer/signaling"

export interface CaptchaStatus {
  /** Empty when the server has Turnstile off (local dev or not configured). */
  siteKey: string
  /** The request already carries a signed pass cookie. */
  human: boolean
}

/** Read the public Turnstile settings; if the server is unreachable the app's own errors take over. */
export async function captchaStatus(): Promise<CaptchaStatus> {
  try {
    const cfg = await fetchConfig()
    return { siteKey: cfg.turnstileSiteKey ?? "", human: cfg.human ?? false }
  } catch {
    return { siteKey: "", human: true }
  }
}

/** Exchange a Turnstile token for the signed `human` cookie. */
export async function verifyCaptcha(token: string): Promise<boolean> {
  try {
    const r = await fetch("/api/verify", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ token }),
    })
    return r.ok
  } catch {
    return false
  }
}
