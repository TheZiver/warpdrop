import { Button } from "@/components/ui/button"
import { Pizza } from "@/components/pizza"
import { verifyCaptcha } from "@/lib/captcha"
import { useEffect, useRef, useState } from "react"

interface TurnstileOptions {
  sitekey: string
  theme?: "light" | "dark" | "auto"
  callback: (token: string) => void
  "error-callback"?: () => void
  "expired-callback"?: () => void
}

interface Turnstile {
  render: (el: HTMLElement, opts: TurnstileOptions) => string
  reset: (id?: string) => void
  remove: (id?: string) => void
}

declare global {
  interface Window {
    turnstile?: Turnstile
  }
}

const SCRIPT = "https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit"
let loading: Promise<void> | null = null

function loadTurnstile(): Promise<void> {
  if (window.turnstile) return Promise.resolve()
  loading ??= new Promise((resolve, reject) => {
    const s = document.createElement("script")
    s.src = SCRIPT
    s.async = true
    s.onload = () => resolve()
    s.onerror = () => {
      loading = null
      reject(new Error("turnstile failed to load"))
    }
    document.head.append(s)
  })
  return loading
}

/** Full-page gate: prove human once, then the app mounts and /ws sends the signed cookie. */
export function CaptchaGate({ siteKey, onPass }: { siteKey: string; onPass: () => void }) {
  const box = useRef<HTMLDivElement>(null)
  const pass = useRef(onPass)
  pass.current = onPass
  const [error, setError] = useState("")
  const [checking, setChecking] = useState(false)

  useEffect(() => {
    let live = true
    let widget: string | null = null
    void loadTurnstile()
      .then(() => {
        if (!live || !box.current || !window.turnstile) return
        widget = window.turnstile.render(box.current, {
          sitekey: siteKey,
          theme: "dark",
          callback: (token) => {
            setChecking(true)
            void verifyCaptcha(token).then((ok) => {
              if (!live) return
              if (ok) {
                pass.current()
                return
              }
              setChecking(false)
              setError("Check failed — please try again.")
              if (widget) window.turnstile?.reset(widget)
            })
          },
          "error-callback": () => live && setError("The human check hit an error — reload if it stays stuck."),
          "expired-callback": () => {
            if (widget) window.turnstile?.reset(widget)
          },
        })
      })
      .catch(() => live && setError("Could not load the human check. Reload the page."))
    return () => {
      live = false
      if (widget) window.turnstile?.remove(widget)
    }
  }, [siteKey])

  return (
    <div className="mx-auto flex w-full max-w-md flex-col items-center gap-4 rounded border border-pizza-crust/40 p-8 text-center">
      <Pizza className="size-10" />
      <h1 className="font-serif text-2xl tracking-tight">One quick check</h1>
      <p className="text-sm text-muted-foreground">
        Prove you're a person, then send your files.
      </p>
      <div ref={box} />
      {checking && !error && <p className="text-sm text-muted-foreground">Checking…</p>}
      {error && (
        <div className="flex flex-col items-center gap-3">
          <p className="text-sm text-destructive">{error}</p>
          <Button variant="outline" size="sm" onClick={() => window.location.reload()}>
            Reload
          </Button>
        </div>
      )}
    </div>
  )
}
