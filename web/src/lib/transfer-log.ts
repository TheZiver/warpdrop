import { create } from "zustand"

export interface LogLine {
  t: number
  text: string
}

interface TransferLogState {
  lines: LogLine[]
  push(text: string): void
  clear(): void
}

const MAX_LINES = 200

export const useTransferLog = create<TransferLogState>((set) => ({
  lines: [],
  push: (text) =>
    set((s) =>
      // a status can repeat (e.g. "receiving" on each reconnect); keep the console readable
      s.lines.at(-1)?.text === text
        ? s
        : { lines: [...s.lines.slice(-(MAX_LINES - 1)), { t: Date.now(), text }] },
    ),
  clear: () => set({ lines: [] }),
}))

export const log = (text: string) => useTransferLog.getState().push(text)
