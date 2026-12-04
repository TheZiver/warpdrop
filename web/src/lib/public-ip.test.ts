import { describe, expect, it } from "vitest"
import { srflxAddress } from "@/lib/public-ip"

describe("srflxAddress", () => {
  it("reads the public address of a server-reflexive candidate", () => {
    expect(
      srflxAddress(
        "candidate:842163049 1 udp 1677729535 203.0.113.5 54321 typ srflx raddr 0.0.0.0 rport 0",
      ),
    ).toBe("203.0.113.5")
  })

  it("unmaps an IPv4-mapped IPv6 address", () => {
    expect(srflxAddress("candidate:1 1 udp 1 ::ffff:198.51.100.7 5000 typ srflx")).toBe(
      "198.51.100.7",
    )
  })

  it("ignores host, relay and prflx candidates", () => {
    expect(srflxAddress("candidate:1 1 udp 1 192.168.1.4 5000 typ host")).toBeUndefined()
    expect(srflxAddress("candidate:1 1 udp 1 203.0.113.9 5000 typ relay")).toBeUndefined()
    expect(srflxAddress("candidate:1 1 udp 1 203.0.113.9 5000 typ prflx")).toBeUndefined()
  })
})
