<script setup lang="ts">
/**
 * "Programs Reel uses" on This Mac: whether Reel's own PATH has git, gh, glab and Claude Code, the version a stage
 * finds, and for gh and glab whether an account is signed in. Where all is well it says nothing more; where it is
 * not, it says what that stops and the command that mends it. Which programs there are is known at once, the rest
 * comes after.
 */
import type { Program, ProgramAnswer } from '../settings'
import Command from './Command.vue'
import NoData from './NoData.vue'
import SettingRow from './SettingRow.vue'

defineProps<{ programs: Program[]; answers?: Partial<Record<Program['name'], ProgramAnswer>>; mine?: boolean }>()

const names = { git: 'git', gh: 'gh', glab: 'glab', claude: 'Claude Code' }
// Both forges are named: this list is of this Mac, not of one project's forge, whose words forge.ts has.
const services = { gh: 'GitHub', glab: 'GitLab' } as const
const installs = { git: 'xcode-select --install', gh: 'brew install gh', glab: 'brew install glab', claude: 'brew install --cask claude-code' }

/** A missing gh or glab is a fault only where a project of this Mac is on its forge. */
const needed = (name: Program['name'], answer?: ProgramAnswer) => (name !== 'gh' && name !== 'glab') || !!answer?.project
</script>

<template>
    <section aria-labelledby="programs">
        <h2 id="programs">Programs Reel uses</h2>
        <table class="set-table">
            <tbody>
                <SettingRow v-for="p in programs" :key="p.name" :name="names[p.name]">
                    <span v-if="!p.found" :class="{ 'tone-fail': needed(p.name, answers?.[p.name]) }">Not found</span>
                    <span v-else-if="!answers?.[p.name]" class="c2">Found</span>
                    <!-- One line: a code that stands alone in the cell is a block of its own. -->
                    <span v-else>
                        <code v-if="answers[p.name]!.version">{{ answers[p.name]!.version }}</code>
                        <NoData v-else why="The program did not say its version" /><template v-if="answers[p.name]!.account === 'yes'">, signed in</template><template v-else-if="answers[p.name]!.account === 'no'">, <span class="tone-fail">not signed in</span></template><template v-else-if="answers[p.name]!.account === 'unknown'">, sign-in not known</template>
                    </span>
                    <template #means>
                        <template v-if="!p.found">
                            <template v-if="p.name === 'git'">No run can start without it.</template>
                            <template v-else-if="p.name === 'claude'">Reel’s agents run on it.</template>
                            <template v-else-if="answers?.[p.name]?.project">{{ answers[p.name]!.project }} is on {{ services[p.name] }}, and Reel sends its work there with {{ p.name }}.</template>
                            <template v-else>Only a project on {{ services[p.name] }} needs it.</template>
                            <span class="set-commands"><Command :text="installs[p.name]" /></span>
                            <span v-if="mine">If a terminal finds it, run <code>reel login on</code> there.</span>
                        </template>
                        <template v-else-if="answers?.[p.name]">
                            <template v-if="(p.name === 'gh' || p.name === 'glab') && answers[p.name]!.account === 'no'">
                                {{ answers[p.name]!.project }} is on {{ services[p.name] }}, and no account is signed in for it.
                                <template v-if="p.name === 'glab'"> Sign in with a personal token: a login through the browser expires, and Reel does not take it.</template>
                                <span class="set-commands"><Command :text="p.name + ' auth login'" /></span>
                            </template>
                            <template v-else-if="answers[p.name]!.account === 'unknown'">
                                Whether an account is signed in cannot be told: this Mac may be offline, or {{ p.name }} too old.
                                <span class="set-commands"><Command :text="'brew upgrade ' + p.name" /></span>
                            </template>
                            <template v-if="!answers[p.name]!.version">
                                It is there, but Reel’s sandbox got no version from it.
                                <!-- /usr/bin/git is on every Mac, and without the tools it only asks for them. -->
                                <template v-if="p.name === 'git'">
                                    The git of macOS works only with the command line tools.
                                    <span class="set-commands"><Command :text="installs.git" /></span>
                                </template>
                            </template>
                        </template>
                    </template>
                </SettingRow>
            </tbody>
        </table>
    </section>
</template>
