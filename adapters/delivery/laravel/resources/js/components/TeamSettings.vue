<script setup lang="ts">
import { choicesOf } from '../choice'
import { computed, nextTick, ref, watch } from 'vue'
import { useForge } from '../forge'
import { fullRunNames, valueNames, type Team, type TeamChange, type TeamSetting } from '../settings'
import { reload } from '../socket'
import { useTeamForm } from '../teamForm'
import type { Level } from '../types'
import Dropdown from './Dropdown.vue'
import Icon from './Icon.vue'
import PathList from './PathList.vue'
import TeamChangeState from './TeamChangeState.vue'
import TeamPreview from './TeamPreview.vue'

/** What the team's file sets, and the change of it: gathered, shown and then sent as one. */
const props = defineProps<{
    team: Team
    /** Why git.base_branch holds runs back, which only the forge could tell; "" when it does not. */
    base: string
    change: TeamChange | null
    /** The address of the project, and its level: what is shown depends on it. */
    address: string
    level: Level
}>()

const form = useTeamForm(
    () => props.address,
    () => props.team,
)
const { template, carry, fullRun, keys, typed, errors, shown, loading, failed, open, dirty, busy, refusal } = form

const forge = useForge()
const absent = computed(() => props.team.state === 'absent')
const closed = computed(() => !!props.change?.underWay)
const editable = computed(() => props.team.state !== 'unreadable' && props.team.editable)
const suggested = computed(() => (props.team.found ?? []).filter((path) => !carry.value.includes(path)))
/** There is something to show: an edit, or a file that is not made yet. */
const ready = computed(() => !closed.value && (absent.value || dirty.value))

const own: Record<string, string> = { 'git.branch_template': 'team-template', 'worktree.carry': 'team-path', 'verify.full_run': 'team-full-run' }
/** The id of the field that changes the key, or "" where none does. */
const fieldOf = (row: TeamSetting) => (editable.value ? (own[row.key] ?? (row.kind && 'team-' + row.key.replace(/\W/g, '-'))) : '')
const word = (key: string, value: string) => valueNames[key]?.[value] ?? value
function set(key: string, values: string[]) {
    keys.value[key] = values
    errors.value[key] = ''
}

// The file is another once a change is merged.
watch(
    () => props.change?.state,
    (now, was) => now === 'merged' && was && reload(['team']),
)
watch(
    () => props.level,
    () => open.value && form.show(),
)

// The focus goes with what takes the place of the other.
const panel = ref<HTMLElement>()
const button = ref<HTMLButtonElement>()
async function show() {
    const done = form.show()
    await nextTick()
    panel.value?.focus()
    await done
    await nextTick()
    if (!open.value) document.querySelector<HTMLElement>('#team-fields [aria-invalid="true"]')?.focus()
}
async function back() {
    form.back()
    await nextTick()
    button.value?.focus()
}
</script>

<template>
    <section aria-labelledby="team-settings">
        <h2 id="team-settings">Team settings</h2>
        <p v-if="team.holds || base" class="banner fails set-holds">
            <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ team.holds || base }}</span>
        </p>
        <TeamChangeState v-if="change" :change="change" :retry="editable && !open && ready" :busy="busy" @again="show" />
        <p v-if="team.state === 'unreadable'" class="set-note tone-fail" role="alert">{{ team.reason }}</p>

        <div v-else-if="open" ref="panel" class="set-preview" tabindex="-1" role="group" aria-label="The change">
            <p v-if="errors.changed" class="tone-fail" role="alert">{{ errors.changed }}</p>
            <p v-if="loading" class="c2" role="status">Reading what would change. Reel asks git and {{ forge.service }}, which may take a while.</p>
            <p v-if="failed" class="tone-fail" role="alert">{{ failed }}</p>
            <TeamPreview v-if="shown" :preview="shown.preview" />
            <p v-if="errors.general" class="tone-fail" role="alert">{{ errors.general }}</p>
            <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
            <div class="actions">
                <button v-if="shown" type="button" class="btn primary" :disabled="busy || closed" @click="form.send()">
                    {{ busy ? 'Sending' : 'Send to the team' }}
                </button>
                <button v-if="failed" type="button" class="btn" @click="show">Try again</button>
                <button type="button" class="btn" :disabled="busy" @click="back">Back</button>
            </div>
        </div>

        <form v-else id="team-fields" @submit.prevent="show">
            <p v-if="absent" class="set-note">
                There is no <code>.ai/config.yaml</code> yet. Reel uses its defaults.
                <template v-if="editable">Set these now or later.</template>
            </p>
            <table class="set-table">
                <tbody>
                    <tr v-for="row in team.rows" :key="row.key">
                        <th scope="row">
                            <label v-if="fieldOf(row)" :for="fieldOf(row)"><code>{{ row.key }}</code></label>
                            <code v-else>{{ row.key }}</code>
                        </th>
                        <td v-if="editable && row.key === 'git.branch_template'" class="set-value">
                            <input
                                id="team-template"
                                v-model="template"
                                type="text"
                                class="field mono"
                                placeholder="task/{id}"
                                autocomplete="off"
                                spellcheck="false"
                                :disabled="closed"
                                :aria-invalid="!!errors.branch_template"
                                :aria-describedby="errors.branch_template ? 'team-template-error' : undefined"
                                @input="errors.branch_template = ''"
                            />
                            <p v-if="errors.branch_template" id="team-template-error" class="tone-fail" role="alert">{{ errors.branch_template }}</p>
                        </td>
                        <td v-else-if="editable && row.key === 'worktree.carry'" class="set-value">
                            <PathList
                                id="team-path"
                                v-model="carry"
                                v-model:typed="typed[row.key]"
                                placeholder="node_modules"
                                :found="suggested"
                                :disabled="closed"
                                :invalid="!!errors.carry"
                                :describedby="errors.carry ? 'team-path-error' : undefined"
                                @update:model-value="errors.carry = ''"
                                @update:typed="errors.carry = ''"
                            />
                            <p v-if="errors.carry" id="team-path-error" class="tone-fail" role="alert">{{ errors.carry }}</p>
                        </td>
                        <td v-else-if="editable && row.key === 'verify.full_run'" class="set-value">
                            <Dropdown id="team-full-run" v-model="fullRun" :options="choicesOf(fullRunNames)" :disabled="closed" />
                            <span v-if="!row.set && fullRun === team.fullRun" class="tag">default</span>
                        </td>
                        <td v-else-if="fieldOf(row)" class="set-value">
                            <PathList
                                v-if="row.kind === 'list'"
                                :id="fieldOf(row)"
                                v-model:typed="typed[row.key]"
                                :model-value="keys[row.key] ?? []"
                                placeholder="scripts/check.sh"
                                :disabled="closed"
                                :invalid="!!errors[row.key]"
                                :describedby="errors[row.key] ? fieldOf(row) + '-error' : undefined"
                                @update:model-value="set(row.key, $event)"
                                @update:typed="errors[row.key] = ''"
                            />
                            <Dropdown
                                v-else-if="row.kind === 'choice'"
                                :id="fieldOf(row)"
                                :model-value="keys[row.key]?.[0] ?? ''"
                                :options="row.choices.map((value) => ({ value, name: word(row.key, value) }))"
                                :disabled="closed"
                                @update:model-value="set(row.key, [$event])"
                            />
                            <input
                                v-else
                                :id="fieldOf(row)"
                                :value="keys[row.key]?.[0]"
                                type="text"
                                class="field mono"
                                :placeholder="row.set ? '' : row.value"
                                autocomplete="off"
                                spellcheck="false"
                                :disabled="closed"
                                :aria-invalid="!!errors[row.key]"
                                :aria-describedby="errors[row.key] ? fieldOf(row) + '-error' : undefined"
                                @input="set(row.key, [($event.target as HTMLInputElement).value])"
                            />
                            <span v-if="row.kind === 'choice' && !row.set && keys[row.key]?.[0] === row.now[0]" class="tag">default</span>
                            <p v-if="errors[row.key]" :id="fieldOf(row) + '-error'" class="tone-fail" role="alert">{{ errors[row.key] }}</p>
                        </td>
                        <td v-else class="set-value">{{ word(row.key, row.value) }} <span v-if="!row.set" class="tag">default</span></td>
                        <td class="set-means c2">{{ row.means }}</td>
                    </tr>
                </tbody>
            </table>
            <div v-if="editable" class="set-actions">
                <button ref="button" type="submit" class="btn primary" :disabled="!ready">{{ absent ? 'Show the file' : 'Show the change' }}</button>
                <span v-if="closed" class="c3">The fields are closed while the last change is under way.</span>
                <span v-else-if="!ready" class="c3">Edit a value to see what would change.</span>
                <span v-else-if="dirty" class="c3">Not sent yet.</span>
            </div>
        </form>

        <p v-if="team.why && team.state !== 'unreadable'" class="set-note c2">{{ team.why }}</p>
        <p v-if="team.commit" class="set-note c3">
            The same for everybody who works on the project, read from <code>.ai/config.yaml</code> at commit <code>{{ team.commit.slice(0, 10) }}</code>.
            <template v-if="editable">To change a key that has no field here, edit the file and commit it.</template>
            <template v-else>To change one, edit the file and commit it.</template>
        </p>
    </section>
</template>
