// The weekly output figures the Measured results page prints, and the values it
// derives from them. The page computes every per-NT$1,000 value and ratio here
// from the printed figures, so it cannot disagree with itself.

/** One period of the author's measurement: weekly medians and the plan paid. */
export interface Period {
  mergedPullRequests: number
  linesChanged: number
  /** Monthly subscription in New Taiwan dollars. */
  monthlyPlan: number
  /** First and last day of the period, as ISO dates, both inclusive. */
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

const DAY = 86_400_000

/** How many whole weeks the period covers, counting both end days. */
export const weeksText = (period: Period) =>
  String(Math.round(((Date.parse(period.to) - Date.parse(period.from)) / DAY + 1) / 7))

/**
 * The exchange rate behind every US dollar amount. It is fixed on purpose, with no
 * live lookup: the amounts are approximate and must read the same on every visit.
 * Source: Focus Taiwan (CNA), Taipei close on 2026-12-16.
 */
export const exchangeRate = {
  ntdPerUsd: 33.098,
  date: '2026-12-16',
  source: 'https://focustaiwan.tw/business/202612160014',
}

/** The approximate US dollar value of a New Taiwan dollar amount. */
export const usdText = (ntd: number) => rounded(ntd / exchangeRate.ntdPerUsd)

/** The date of the exchange rate, shared by the page and the cards that link to it. */
export const rateDateText = exchangeRate.date
