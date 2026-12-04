import { beforeEach, describe, expect, it } from "vitest"
import { log, useTransferLog } from "@/lib/transfer-log"

const lines = () => useTransferLog.getState().lines

describe("transfer log", () => {
  beforeEach(() => useTransferLog.getState().clear())

  it("keeps a repeated status out of the console", () => {
    log("receiving")
    log("receiving")
    log("done")
    expect(lines().map((l) => l.text)).toEqual(["receiving", "done"])
  })

  it("caps the history so a long transfer cannot grow it without bound", () => {
    for (let i = 0; i < 250; i++) log(`line ${i}`)
    expect(lines()).toHaveLength(200)
    expect(lines()[0]?.text).toBe("line 50")
  })
})
