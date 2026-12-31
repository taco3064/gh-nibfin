// The words of a running or queued job, the same on the status card and the
// Issue card.

import type { CardText } from '@/lib/card-text'
import { waitingWords } from '@/lib/nibfin'
import type { WorkerJob } from '@/lib/status'

// jobWords says where a job runs, or why it is queued. A job that waits for a
// free place names the station that holds it, when the answer gives a name.
export function jobWords(j: WorkerJob, text: CardText): string {
  if (j.state === 'running') return j.host ? text.t('job.runningOn', { host: j.host }) : text.t('job.running')
  const reason = j.waiting ? waitingWords(j.waiting, text) : undefined
  if (!reason) return j.host ? text.t('job.queuedOn', { host: j.host }) : text.t('job.queued')
  if (typeof j.station === 'string' && j.station) return text.t('job.queuedAt', { station: j.station, reason })
  return j.host ? text.t('job.queuedForOn', { reason, host: j.host }) : text.t('job.queuedFor', { reason })
}
