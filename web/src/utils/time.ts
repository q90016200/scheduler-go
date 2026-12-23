export function formatTime(unixSeconds?: number | null) {
  if (!unixSeconds) return '-'
  return new Date(unixSeconds * 1000).toLocaleString()
}

export const formatMs = (ms: number) => (Math.round(ms) < 1000 ? `${Math.round(ms)} ms` : `${(ms / 1000).toFixed(2)} s`)

// 舊紀錄沒有 duration_ms，退回只到秒的開始／結束時間差
export function formatDuration(r: { duration_ms?: number | null; started_at: number; finished_at: number }) {
  if (r.duration_ms != null) return formatMs(r.duration_ms)
  return r.finished_at && r.started_at ? `${Math.max(0, r.finished_at - r.started_at)} s` : '-'
}
