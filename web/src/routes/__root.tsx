import { AsciiLogo } from "@/components/ascii-logo"
import { NearbyHost } from "@/components/nearby-host"
import { Pizza } from "@/components/pizza"
import { ThemeToggle } from "@/components/theme-toggle"
import { buttonVariants } from "@/components/ui/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Toaster } from "@/components/ui/toast"
import { Outlet, createRootRoute, useLocation } from "@tanstack/react-router"
import { useEffect, useState } from "react"

export const Route = createRootRoute({
  component: Root,
  notFoundComponent: NotFound,
})

function Root() {
  // a receiver landed here for one transfer, and About has its own intro: the product headline fits neither
  const ownHero = useLocation({
    select: (l) => l.pathname.startsWith("/r/") || l.pathname === "/about",
  })
  return (
    <Toaster>
      <div className="flex min-h-svh flex-col">
        <ThemeToggle />
        <main className="mx-auto flex w-full max-w-3xl flex-1 flex-col gap-10 px-4 pt-16 pb-16 sm:px-6 sm:pt-20">
          {!ownHero && (
            <section className="flex flex-col gap-5">
              <AsciiLogo />
              <div className="flex flex-col gap-2">
                <h1 className="font-serif text-2xl tracking-tight text-balance sm:text-3xl">
                  <Pizza className="mr-1.5 -mt-1 inline-block size-6 sm:size-7" />
                  Files, one device to another.
                </h1>
                <p className="text-base leading-relaxed text-pretty text-muted-foreground">
                  Always end-to-end encrypted. Direct between devices when the network allows it,
                  through a relay when it doesn't. Open this website on any device.
                </p>
                <ClientIP />
              </div>
            </section>
          )}
          <Outlet />
          <NearbyHost />
        </main>
      </div>
    </Toaster>
  )
}

/** The visitor's own address, as this server sees it: useful when a relay or NAT is involved. */
function ClientIP() {
  const [ip, setIp] = useState("")
  useEffect(() => {
    const ctl = new AbortController()
    fetch("/api/ip", { cache: "no-store", signal: ctl.signal })
      .then((r) => (r.ok ? (r.json() as Promise<{ ip?: string }>) : null))
      .then((d) => {
        if (d?.ip) setIp(d.ip)
      })
      .catch(() => {})
    return () => ctl.abort()
  }, [])
  if (!ip) return null
  return <p className="font-mono text-xs text-muted-foreground">Your IP: {ip}</p>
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
