import { moment } from './format'
import type { Bot } from './settings'

/** The card of a run's issue on the team's board, as Reel's records have it. */
export interface Card {
    issue: string
    /** "" before the first reading. */
    column: string
    byReel: boolean
    at: string | null
    /** The column an event led to while the card was let be, "" for none; left says that the person let it be. */
    instead: string
    left: boolean
    /** Where a move under way leads, and where the person said to move it; "" for none. */
    moving: string
    order: string
    ask: CardAsk | null
    /** Why the board is not read, recorded at unreadAt after a day of it: at once where it answers and gives the card no place, which unclear says. */
    unread: string
    unreadAt: string | null
    unclear: boolean
}

export interface CardAsk {
    seq: number
    why: string
    column: string
    to: string
}

/** What the default branch says of the board, all that a yes covers. */
export interface Board {
    found: boolean
    /** Why it cannot be taken, "" when it can. */
    problem: string
    digest: string
    allowed: boolean
    allowedAt: string | null
    command: string[]
    hosts: string[]
    reads: string[]
    /** A tracker that is asked over HTTP, in place of a program with its hosts and files. */
    http: BoardHTTP | null
    columns: string[]
    /** What the tracker calls the columns, by their names. */
    ids: Record<string, string> | null
    policy: string
    moves: BoardMove[]
    read: BoardCall
    move: BoardCall
    /** Where a reading has the card that the move names, "" where the move names the issue itself. */
    item: string
    /** The column of a card that has none in the tracker, "" where that is no card. */
    none: string
    /** Where a reading has the id a column is known by, "" where it goes by its name. */
    columnId: string
    /** What a move does besides moving the card, "" for nothing Reel knows of. */
    effect: string
}

export interface BoardMove {
    event: string
    stage: string
    column: string
}

export interface BoardCall {
    tool: string
    /** The first line of a request over HTTP, whose body is in arguments, "" for none. */
    request: string
    arguments: string
    /** Where the answer of a reading has the column, and that about a token the name. */
    column: string
}

export interface BoardHTTP {
    address: string
    /** Where a person opens the board, "" where the section does not say. */
    page: string
    /** The program that holds the token, "" for one that was typed. */
    from: string
    /** The header the token goes in, with words in the place of the token. */
    header: string
    who: BoardCall
    /** as is whose the token was when it was saved, others the other projects it serves. */
    token: Bot & { as: string; others: string[] }
}

/** A tracker with a token on this Mac. */
export interface KeptTracker extends Bot {
    address: string
    as: string
    projects: string[]
}

const reasons: Record<string, (ask: CardAsk) => string> = {
    failed: (a) => `A move of the card did not come through, and it is in ${a.column}.`,
    lost: (a) => `A move of the card was cut off, and it is in ${a.column}.`,
    unknown: (a) => `The card is in ${a.column}, a column the project does not list.`,
    back: (a) => `Somebody took the card back to ${a.column}.`,
    behind: (a) => `An event leads the card back from ${a.column} to ${a.to}.`,
    gone: (a) => `Reel put the card in a column the project does not list any more, and it is in ${a.column}.`,
}
export const asks = (ask: CardAsk) => reasons[ask.why]?.(ask) ?? `The card is in ${ask.column}.`

/** Where a move of the card that is not over leads, "" for none. */
export const goes = ({ moving, order }: Card) =>
    moving ? `A move to ${moving} is under way.` : order ? `Reel moves it to ${order} once the board answers.` : ''

/** Why it is not known where the card is now. */
export const unread = (c: Card) =>
    c.unclear
        ? `Since ${moment(c.unreadAt!)} Reel cannot tell from the board where the card is: ${c.unread}`
        : `By ${moment(c.unreadAt!)} the board had not been read for a day: ${c.unread}`

/** What each policy does with a card that is not where an event leads. */
export const policies: Record<string, string> = {
    forward: 'Cards go forward by themselves. An event that leads back moves nothing.',
    ask: 'Cards go forward by themselves. Reel asks before it moves one back.',
    free: 'Cards go forward and back by themselves, back only where Reel put them.',
}

/** What a person has to know of a token that a program holds and that goes to the address. */
export const lent = (address: string) =>
    `This token is not kept by Reel. It may do more than Reel does with it: Reel sends it to ${address.replace(/^https:\/\//, '')} alone, with the requests shown below.`

/** What a yes to a board means for others. */
export const teamSees = (http: boolean) =>
    `The whole team sees the cards move, ${http ? 'in your name' : 'in the name of the login this program uses'}. Reel does not see the tasks of the same issue in ` +
    'other clones, so a card may be moved on while a colleague still works on that issue. If this text changes, Reel asks again.'

const events: Record<string, string> = { started: 'A run starts', merged: 'The work is merged' }
export function when(move: BoardMove, request: string): string {
    if (move.event === 'opened') return `The ${request} is opened`
    if (move.event === 'waiting') return `The stage ${move.stage} begins to wait`
    if (move.event === 'ended') return `The stage ${move.stage} is over`
    return events[move.event] ?? move.event
}
