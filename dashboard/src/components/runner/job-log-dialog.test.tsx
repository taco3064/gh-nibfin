import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { jobLogPath, LogError } from './job-log-dialog'

const id = '0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11'
const text = (html: string) => html.replaceAll('<!-- -->', '').replace(/<[^>]+>/g, '')

describe('jobLogPath', () => {
  it('reads the Runner view job through the job route', () => {
    expect(jobLogPath(id)).toBe(`/api/job-log?id=${id}`)
  })

  it('reads an Issue run record through the Issue route with the repo, number and id encoded', () => {
    expect(jobLogPath(id, { repo: 'github.com/o/r', number: 7 })).toBe(`/api/issue-run-log?repo=github.com%2Fo%2Fr&number=7&id=${id}`)
  })
})

describe('LogError', () => {
  const error = { code: 'podman_failed', message: 'no container' }

  it('shows the original code and message', () => {
    const html = renderToStaticMarkup(<LogError id={id} error={error} elsewhere={false} />)
    expect(text(html)).toContain('The log could not be read: podman_failed: no container')
    expect(html).not.toContain('log-elsewhere')
  })

  it('says the log is on the host that ran the job, with the command, for an Issue run record', () => {
    for (const code of ['host_log_missing', 'podman_failed', 'not_found']) {
      const html = renderToStaticMarkup(<LogError id={id} error={{ code, message: 'm' }} elsewhere />)
      expect(text(html)).toContain(`${code}: m`)
      expect(text(html)).toContain('The log stays on the host that ran the job')
      expect(text(html)).toContain(`nibfin host log ${id}`)
    }
  })
})
