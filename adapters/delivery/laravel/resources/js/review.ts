// Whose turn it is in the review of a pull request, in words: for the route, the rounds and the page of the reviews.
import { duration } from './format'
import type { Review, Reviewer, ReviewWait } from './types'

/** Who reviews. The forge does not name some, and Service says which forge that is. */
export function reviewer({ name, kind }: Pick<Reviewer, 'name' | 'kind'>, Service: string): string {
    if (!name) return (kind === 'team' ? 'a team ' : 'an account ') + Service + ' does not name'
    return kind === 'person' ? name : name + ' ' + kind
}

/** The time at which the review stands: what nobody reads any more does not go on counting. */
export const readTo = (review: Review, now: number) => (review.unreadAt ? Date.parse(review.unreadAt) : now)

export const rounds = (n: number) => n + (n === 1 ? ' round' : ' rounds')

/** The rounds so far, who is to review and whether fixes are awaited, each since the longest wait. Bots are not waited for. */
export function turns(review: Review | null | undefined, now: number, Service: string): string[] {
    if (!review?.read || review.error) return []
    const out = review.rounds ? [rounds(review.rounds)] : []
    if (review.over) return out
    const say = (who: Reviewer[], wait: (r: Reviewer) => ReviewWait | null | undefined, words: string) => {
        if (!who.length) return
        const since = who.map((r) => Date.parse(wait(r)?.from ?? ''))
        // The longest wait is not known while one of them is not.
        out.push(words + (since.some(Number.isNaN) ? ', wait: no data' : ', ' + duration(Math.max(0, readTo(review, now) - Math.min(...since)))))
    }
    const people = review.reviewers.filter((r) => r.kind !== 'bot')
    const asked = people.filter((r) => r.state === 'new' || r.state === 'follow_up')
    say(asked, (r) => r.rounds.at(-1)?.review, (asked.length > 2 ? asked.length : asked.map((r) => reviewer(r, Service)).join(' and ')) + ' to review')
    say(people.filter((r) => r.state === 'author'), (r) => r.rounds.at(-1)?.fixes, 'fixes awaited')
    return out
}
