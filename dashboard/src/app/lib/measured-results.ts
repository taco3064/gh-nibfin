// The weekly output figures the Measured results page prints, and the values it
// derives from them. The page computes every per-NT$1,000 value and ratio here
// from the printed figures, so it cannot disagree with itself.

/** One period of the author's measurement: weekly medians and the plan paid. */
export interface Period {
  mergedPullRequests: number
  linesChanged: number
  /** Monthly subscription in New Taiwan dollars. */
  monthlyPlan: number
  /** First and last day of the period (ISO dates, both included). */
  from: string
  to: string
}

export const before: Period = { mergedPullRequests: 14, linesChanged: 22_000, monthlyPlan: 3_200, from: '2026-07-01', to: '2026-10-31' }

export const withNibfin: Period = { mergedPullRequests: 275, linesChanged: 120_000, monthlyPlan: 6_300, from: '2026-11-02', to: '2026-12-10' }

type Measure = 'mergedPullRequests' | 'linesChanged'

const perThousand = (period: Period, measure: Measure) => period[measure] / (period.monthlyPlan / 1_000)

// Two significant figures: the inputs are themselves approximate.
const rounded = (value: number) => Number(value.toPrecision(2)).toLocaleString('en-US')

/** The printed figure, grouped by thousands. */
export const figure = (value: number) => value.toLocaleString('en-US')

/** A weekly median per NT$1,000 of monthly subscription. */
export const perThousandText = (period: Period, measure: Measure) => rounded(perThousand(period, measure))

/** How many times the output per NT$1,000 is with Nibfin, compared with before. */
export const ratioText = (measure: Measure) => rounded(perThousand(withNibfin, measure) / perThousand(before, measure))

/**
 * The exchange rate behind every approximate US$ value: New Taiwan dollars per US dollar on the
 * measurement date. Source: Federal Reserve H.10 noon buying rate, FRED series DEXTAUS.
 */
export const usdRate = { twdPerUsd: 33.05, date: '2026-12-10' }

/** An approximate US$ value for an amount in New Taiwan dollars. */
export const usdText = (twd: number) => rounded(twd / usdRate.twdPerUsd)

/** How many weeks a period covers, counting both its first and last day, rounded to a whole number. */
export const weeksText = (period: Period) => {
  const days = (Date.parse(period.to) - Date.parse(period.from)) / 86_400_000 + 1
  return String(Math.round(days / 7))
}
