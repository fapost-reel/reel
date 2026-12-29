/** What was and is to be said to the team in its channel about the pull request of a run. */
export interface Channel {
    /** The message nobody has decided about yet, or one on its way. */
    ask: ChannelMessage | null
    sent: ChannelMessage[]
    /** The pull request ended: nobody reads the thread any more. */
    over: boolean
    /** The thread of the request was read. */
    read: boolean
    /** What the team did under the request: whole numbers only, no word of a colleague. */
    replies: number
    /** There are more replies than were read, and nobody knows the last. */
    more: boolean
    lastReply: string | null
    reactions: { name: string; count: number }[]
    /** Why the channel cannot be used or read, recorded at unreadAt. */
    unread: string
    unreadAt: string | null
}

export interface ChannelMessage {
    seq: number
    moment: 'opened' | 'fixed' | 'merged'
    state: 'asks' | 'sending' | 'failed' | 'unknown' | 'sent'
    text: string
    channel: string
    team: string
    /** Who it goes out as. */
    as: string
    private: boolean
    /** People of another company read the channel. */
    shared: boolean
    /** The address of the channel, and of the message where it is known. */
    place: string
    link: string
    why: string
    /** Reel looked for it in the channel. */
    looked: boolean
    at: string
}

/** The person's word on a message, which names the question it answers. */
export interface ChannelAnswer {
    [key: string]: string | number
    ask: number
    do: 'send' | 'skip' | 'arrived' | 'lost'
    text: string
}

const moments = { opened: 'Request', fixed: 'Answer to the review', merged: 'Word about the merge' }

export const heading = (m: ChannelMessage) => `${moments[m.moment]} to #${m.channel} in ${m.team}, as ${m.as}`

/** The rights a Slack app needs for the token of its person. */
export const slackScopes = ['chat:write', 'channels:read', 'groups:read', 'channels:history', 'groups:history']

/** Slack's page for a new app with those rights and a token that does not run out, all filled in. */
export const slackApp =
    'https://api.slack.com/apps?new_app=1&manifest_yaml=' +
    encodeURIComponent(
        ['display_information:', '  name: Reel', 'oauth_config:', '  scopes:', '    user:', ...slackScopes.map((s) => '      - ' + s), 'settings:', '  token_rotation_enabled: false', ''].join('\n'),
    )
