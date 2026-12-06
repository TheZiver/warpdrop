import { AsciiLogo } from "@/components/ascii-logo"
import { CaptchaGate } from "@/components/captcha-gate"
import { NearbyHost } from "@/components/nearby-host"
import { Pizza } from "@/components/pizza"
import { ThemeToggle } from "@/components/theme-toggle"
import { buttonVariants } from "@/components/ui/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Spinner } from "@/components/ui/spinner"
import { Toaster } from "@/components/ui/toast"
import { Outlet, createRootRoute, useLocation } from "@tanstack/react-router"
import { useCallback, useEffect, useState } from "react"
import { type CaptchaStatus, captchaStatus } from "@/lib/captcha"
import { type PublicAddress, publicAddress } from "@/lib/public-ip"

export const Route = createRootRoute({
  component: Root,
  notFoundComponent: NotFound,
})

function Root() {
  // a receiver landed here for one transfer, and About has its own intro: the product headline fits neither
  const ownHero = useLocation({
    select: (l) => l.pathname.startsWith("/r/") || l.pathname === "/about",
  })
  const [captcha, setCaptcha] = useState<CaptchaStatus | null>(null)
  useEffect(() => {
    void captchaStatus().then(setCaptcha)
  }, [])
  const passed = useCallback(() => setCaptcha((c) => c && { ...c, human: true }), [])

  // Do not mount the app (and its lobby socket) before the signed pass is in place.
  if (!captcha) {
    return (
      <Toaster>
        <div className="grid min-h-svh place-items-center">
          <Spinner />
        </div>
      </Toaster>
    )
  }
  if (captcha.siteKey && !captcha.human) {
    return (
      <Toaster>
        <div className="flex min-h-svh flex-col">
          <ThemeToggle />
          <main className="mx-auto flex w-full max-w-3xl flex-1 flex-col justify-center px-4 py-16 sm:px-6">
            <CaptchaGate siteKey={captcha.siteKey} onPass={passed} />
          </main>
        </div>
      </Toaster>
    )
  }
  return (
    <Toaster>
      <div className="flex min-h-svh flex-col">
        <ThemeToggle />
        <main className="mx-auto flex w-full max-w-3xl flex-1 flex-col gap-10 px-4 pt-16 pb-16 sm:px-6 sm:pt-20">
          {!ownHero && (
            <section className="flex flex-col gap-5 rounded border border-pizza-crust/40 p-4">
              <AsciiLogo />
              <ClientIP />
              <div className="flex flex-col gap-2">
                <h1 className="font-serif text-2xl tracking-tight text-balance sm:text-3xl">
                  <Pizza className="mr-1.5 -mt-1 inline-block size-6 sm:size-7" />
                  Files, one device to another.
                </h1>
                <p className="text-base leading-relaxed text-pretty text-muted-foreground">
                  Always end-to-end encrypted. Direct between devices when the network allows it,
                  through a relay when it doesn't. Open this website on any device.
                </p>
                <p className="text-xs text-muted-foreground">
                  For best results, use a Chromium-based browser.
                </p>
              </div>
            </section>
          )}
          <Outlet />
          <NearbyHost />
        </main>
        <footer className="mx-auto w-full max-w-3xl px-4 pb-6 text-center text-xs text-muted-foreground sm:px-6">
          made with{" "}
          <a
            href="https://github.com/BioHazard786/warpdrop"
            target="_blank"
            rel="noreferrer"
            className="underline underline-offset-2 hover:text-foreground"
          >
            warpdrop
          </a>{" "}
          + AI :D · find more cool stuff at{" "}
          <a
            href="https://theziver.com"
            target="_blank"
            rel="noreferrer"
            className="underline underline-offset-2 hover:text-foreground"
          >
            theziver.com
          </a>
        </footer>
      </div>
    </Toaster>
  )
}

/** The address a direct peer sees, discovered with the same STUN servers the transfer uses. */
function ClientIP() {
  const [seen, setSeen] = useState<PublicAddress | null>(null)
  const [show, setShow] = useState(false)
  useEffect(() => {
    const ctl = new AbortController()
    void publicAddress(ctl.signal).then((found) => {
      if (!ctl.signal.aborted && found.ips.length > 0) setSeen(found)
    })
    return () => ctl.abort()
  }, [])
  if (!seen) return null
  const country = seen.country ? countryName(seen.country) : ""
  return (
    <div className="flex flex-col gap-1 font-mono text-xs text-destructive">
      <p>
        Your IP:{" "}
        <button
          type="button"
          onClick={() => setShow((v) => !v)}
          aria-pressed={show}
          className="cursor-pointer underline underline-offset-2"
        >
          {show ? seen.ips.join(", ") : "click to show"}
        </button>
        {show && country && ` · ${country}`}
      </p>
      <p>
        Files transfer directly between browsers, so others might see your IP. If you care about
        that, just use a VPN lol
      </p>
    </div>
  )
}

/** "LT" to "Lithuania" without shipping a country table. */
function countryName(code: string) {
  try {
    return new Intl.DisplayNames(["en"], { type: "region" }).of(code) ?? code
  } catch {
    return code
  }
}

function NotFound() {
  return (
    <Empty className="flex-none border-2 border-dashed py-12">
      <EmptyHeader>
        <EmptyTitle className="font-pixel text-6xl leading-none">404</EmptyTitle>
        <EmptyDescription>Nothing here.</EmptyDescription>
      </EmptyHeader>
      <a href="/" className={buttonVariants({ variant: "outline" })}>
        Send a file
      </a>
    </Empty>
  )
}
