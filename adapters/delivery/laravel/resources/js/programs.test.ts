import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import Programs from './components/Programs.vue'
import type { Program, ProgramAnswer } from './settings'

enableAutoUnmount(afterEach)

const there: Program[] = [{ name: 'git', found: true }, { name: 'gh', found: true }, { name: 'glab', found: true }, { name: 'claude', found: true }]
const gone = (...names: string[]) => there.map((p) => ({ ...p, found: !names.includes(p.name) }))
const told = (more: Partial<Record<Program['name'], Partial<ProgramAnswer>>> = {}) =>
    Object.fromEntries(
        there.map((p) => [p.name, { version: { git: '2.51.0', gh: '2.80.0', glab: '1.70.0', claude: '2.1.345' }[p.name], account: '', project: '', ...more[p.name] }]),
    ) as Record<Program['name'], ProgramAnswer>

/** The rows of the list by their name: what stands in the value and in the meaning, and the commands. */
function rows(programs: Program[], answers?: Record<Program['name'], ProgramAnswer>, mine = false) {
    const page = mount(Programs, { props: { programs, answers, mine } })
    const flat = (s: string) => s.replace(/\s+/g, ' ').trim()
    return Object.fromEntries(
        page.findAll('tr').map((r) => [
            r.find('th').text(),
            {
                value: flat(r.find('.set-value').text()),
                means: flat(r.find('.set-means').text().replace(/Copy/g, '')),
                commands: r.findAll('.cmd code').map((c) => c.text()),
                failed: r.find('.set-value .tone-fail').exists(),
            },
        ]),
    )
}

describe('Programs Reel uses', () => {
    it('shows what is there at once, and nothing to do about it', () => {
        const got = rows(there)
        expect(Object.keys(got)).toEqual(['git', 'gh', 'glab', 'Claude Code'])
        for (const row of Object.values(got)) expect(row).toMatchObject({ value: 'Found', means: '', commands: [] })
    })

    it('says nothing beside the version and the sign-in where all is well', () => {
        const got = rows(there, told({ gh: { account: 'yes', project: 'app' } }))
        expect(got.git.value).toBe('2.51.0')
        expect(got.gh.value).toBe('2.80.0, signed in')
        expect(got['Claude Code'].value).toBe('2.1.345')
        for (const row of Object.values(got)) expect(row).toMatchObject({ means: '', commands: [], failed: false })
    })

    it('says how to get git and Claude Code, whatever the projects are', () => {
        const got = rows(gone('git', 'claude'))
        expect(got.git).toMatchObject({ value: 'Not found', commands: ['xcode-select --install'], failed: true })
        expect(got.git.means).toContain('No run can start without it.')
        expect(got['Claude Code']).toMatchObject({ value: 'Not found', commands: ['brew install --cask claude-code'], failed: true })
        expect(got['Claude Code'].means).toContain('Reel’s agents run on it.')
    })

    it('takes a missing gh or glab for a fault only where a project is on that forge', () => {
        const quiet = rows(gone('gh', 'glab'), told({ gh: { version: '' }, glab: { version: '' } }))
        expect(quiet.gh).toMatchObject({ value: 'Not found', failed: false, commands: ['brew install gh'] })
        expect(quiet.gh.means).toContain('Only a project on GitHub needs it.')
        expect(quiet.glab).toMatchObject({ failed: false, commands: ['brew install glab'] })
        expect(quiet.glab.means).toContain('Only a project on GitLab needs it.')
        const needed = rows(gone('gh'), told({ gh: { version: '', project: 'app' } }))
        expect(needed.gh.failed).toBe(true)
        expect(needed.gh.means).toContain('app is on GitHub, and Reel sends its work there with gh.')
    })

    it('says how to sign in where no account is', () => {
        const got = rows(there, told({ gh: { account: 'no', project: 'app' }, glab: { account: 'no', project: 'shop' } }))
        expect(got.gh).toMatchObject({ value: '2.80.0, not signed in', failed: true, commands: ['gh auth login'] })
        expect(got.gh.means).toContain('app is on GitHub, and no account is signed in for it.')
        expect(got.glab).toMatchObject({ failed: true, commands: ['glab auth login'] })
        expect(got.glab.means).toContain('shop is on GitLab, and no account is signed in for it. Sign in with a personal token')
    })

    it('says when a sign-in cannot be told', () => {
        const got = rows(there, told({ glab: { account: 'unknown', project: 'shop' } }))
        expect(got.glab).toMatchObject({ value: '1.70.0, sign-in not known', failed: false, commands: ['brew upgrade glab'] })
        expect(got.glab.means).toContain('Whether an account is signed in cannot be told: this Mac may be offline, or glab too old.')
    })

    it('does not take a program that said no version for a missing one', () => {
        const got = rows(there, told({ gh: { version: '', account: 'yes', project: 'app' }, claude: { version: '' } }))
        expect(got['Claude Code']).toMatchObject({ value: 'no data', means: 'It is there, but Reel’s sandbox got no version from it.', failed: false, commands: [] })
        expect(got.gh.value).toBe('no data, signed in')
    })

    // macOS has a git that only asks for the tools it lacks, so there it is never missing.
    it('says what to install where git gave no version', () => {
        const got = rows(there, told({ git: { version: '' } }))
        expect(got.git).toMatchObject({ value: 'no data', commands: ['xcode-select --install'] })
        expect(got.git.means).toContain('The git of macOS works only with the command line tools')
    })

    it('says of a Reel started at login how to give it what a terminal finds', () => {
        expect(rows(gone('gh'), undefined, true).gh.means).toContain('If a terminal finds it, run reel login on there.')
        expect(rows(gone('gh')).gh.means).not.toContain('reel login on')
    })
})
