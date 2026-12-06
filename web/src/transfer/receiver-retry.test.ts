import { expect, it, vi } from "vitest"

const state = vi.hoisted(() => ({
  peers: 0,
  signals: [] as { t?: string; payload?: unknown }[],
  servers: [] as RTCIceServer[][],
  config: { v: 2, relay: false, maxReceivers: 10, iceServers: [] as RTCIceServer[] },
}))

vi.mock("./device", () => ({
  deviceName: () => "test",
  forceRelay: () => false,
  registerTransport: () => () => {},
}))
vi.mock("./download", () => ({ DownloadSink: class {} }))
vi.mock("./relay-transport", () => ({ RelayTransport: { open: vi.fn() } }))
vi.mock("./rtc", async (orig) => ({
  ...(await orig<typeof import("./rtc")>()),
  isSignalPayload: () => false,
  RtcPeer: class {
    ready: Promise<unknown>
    constructor(o: { iceServers: RTCIceServer[] }) {
      state.servers.push(o.iceServers)
      const first = state.peers++ === 0
      const transport = {
        kind: "rtc",
        close() {},
        send() {},
        drain: async () => {},
        enableCrypto: async () => {},
        localFingerprint: () => "",
        remoteFingerprint: () => "",
        buffered: 0,
        maxMessage: 1,
        onframe: null,
        onclose: null,
      }
      this.ready = first ? Promise.reject(new Error("rtc failed")) : Promise.resolve(transport)
      this.ready.catch(() => {})
    }
    close() {}
  },
}))
vi.mock("./session", () => ({
  ReceiveState: class {
    accepted = false
    files = []
    sas = ""
    discard() {}
  },
  ReceiverSession: class {
    async run() {
      return { status: "done" }
    }
    async waitPeerClose() {}
    cancel() {}
  },
}))
vi.mock("./signaling", () => ({
  wsUrl: () => "ws://test",
  fetchConfig: async () => state.config,
  Signaling: class {
    open = true
    private o: { onMessage: (m: unknown) => void }
    constructor(o: { onMessage: (m: unknown) => void }) {
      this.o = o
    }
    connect() {}
    send(m: { t?: string }) {
      state.signals.push(m)
      if (m.t === "join_room") this.o.onMessage({ t: "joined", peer_id: "p" })
    }
    close() {}
  },
}))

const start = async () => {
  const { ReceiverClient } = await import("./receiver")
  await new ReceiverClient("1234", "amber-otter-kite-moth", () => {}).start()
}

const restarts = () =>
  state.signals.filter(
    (m) => m.payload && (m.payload as { kind?: string }).kind === "restart",
  )

it("retries a direct connection once when the relay is disabled", async () => {
  state.peers = 0
  state.signals = []
  state.servers = []
  state.config = { v: 2, relay: false, maxReceivers: 10, iceServers: [] }
  await start()
  expect(state.peers).toBe(2)
  expect(restarts()).toHaveLength(1)
})

it("tries direct first and only offers TURN on the retry", async () => {
  state.peers = 0
  state.signals = []
  state.servers = []
  state.config = {
    v: 2,
    relay: true,
    maxReceivers: 10,
    iceServers: [
      { urls: ["stun:stun.example.com"] },
      { urls: ["turn:turn.example.com"], username: "u", credential: "c" },
    ],
  }
  await start()
  expect(state.servers).toHaveLength(2)
  expect(state.servers[0].some((s) => `${s.urls}`.startsWith("turn:"))).toBe(false)
  expect(state.servers[1].some((s) => `${s.urls}`.startsWith("turn:"))).toBe(true)
  expect((restarts()[0].payload as { turn?: boolean }).turn).toBe(true)
})
