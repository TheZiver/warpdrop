import { describe, expect, it } from "vitest"
import { selectedPath } from "./rtc"

type Stat = { type: string; [k: string]: unknown }

function pc(stats: Stat[]): RTCPeerConnection {
  const map = new Map(stats.map((s, i) => [String(s.id ?? i), s]))
  return {
    getStats: async () => ({
      forEach: (cb: (s: Stat) => void) => map.forEach(cb),
      get: (id: string) => map.get(id),
    }),
  } as unknown as RTCPeerConnection
}

const candidate = (id: string, candidateType: string): Stat => ({
  id,
  type: "local-candidate",
  candidateType,
})

describe("selectedPath", () => {
  it("reports TURN when the selected pair uses a relay candidate", async () => {
    const conn = pc([
      { id: "t", type: "transport", selectedCandidatePairId: "p" },
      {
        id: "p",
        type: "candidate-pair",
        state: "succeeded",
        localCandidateId: "l",
        remoteCandidateId: "r",
      },
      candidate("l", "relay"),
      candidate("r", "host"),
    ])
    expect(await selectedPath(conn)).toBe("turn")
  })

  it("reports P2P for a direct pair, including the nominated fallback", async () => {
    const conn = pc([
      {
        id: "p",
        type: "candidate-pair",
        state: "succeeded",
        nominated: true,
        localCandidateId: "l",
        remoteCandidateId: "r",
      },
      candidate("l", "srflx"),
      candidate("r", "host"),
    ])
    expect(await selectedPath(conn)).toBe("p2p")
  })

  it("falls back to P2P when stats are unavailable", async () => {
    const conn = { getStats: async () => Promise.reject(new Error("nope")) } as unknown as RTCPeerConnection
    expect(await selectedPath(conn)).toBe("p2p")
  })
})
