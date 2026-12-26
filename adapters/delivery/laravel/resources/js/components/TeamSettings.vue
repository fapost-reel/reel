<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useForge } from '../forge'
import { fullRunNames, type FullRun, type Team, type TeamChange } from '../settings'
import { reload } from '../socket'
import { useTeamForm } from '../teamForm'
import type { Level } from '../types'
import Icon from './Icon.vue'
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
const { template, carry, fullRun, typed, errors, shown, loading, failed, open, dirty, busy, refusal } = form

const forge = useForge()
const absent = computed(() => props.team.state === 'absent')
const closed = computed(() => !!props.change?.underWay)
const editable = computed(() => props.team.state !== 'unreadable' && props.team.editable)
const suggested = computed(() => (props.team.found ?? []).filter((path) => !carry.value.includes(path)))
/** There is something to show: an edit, or a file that is not made yet. */
const ready = computed(() => !closed.value && (absent.value || dirty.value))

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
                            <label v-if="editable && row.key === 'git.branch_template'" for="team-template"><code>{{ row.key }}</code></label>
                            <label v-else-if="editable && row.key === 'worktree.carry'" for="team-path"><code>{{ row.key }}</code></label>
                            <label v-else-if="editable && row.key === 'verify.full_run'" for="team-full-run"><code>{{ row.key }}</code></label>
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
                            <ul v-if="carry.length" class="set-paths">
                                <li v-for="path in carry" :key="path">
                                    <code>{{ path }}</code>
                                    <button type="button" class="btn ghost small" :aria-label="'Remove ' + path" :disabled="closed" @click="form.remove(path)">Remove</button>
                                </li>
                            </ul>
                            <p v-else class="c3">nothing</p>
                            <span class="set-add">
                                <input
                                    id="team-path"
                                    v-model="typed"
                                    type="text"
                                    class="field mono"
                                    placeholder="node_modules"
                                    autocomplete="off"
                                    spellcheck="false"
                                    :disabled="closed"
                                    :aria-invalid="!!errors.carry"
                                    :aria-describedby="errors.carry ? 'team-path-error' : undefined"
                                    @input="errors.carry = ''"
                                    @keydown.enter.prevent="form.addTyped()"
                                />
                                <button type="button" class="btn" :disabled="closed || !typed.trim()" @click="form.addTyped()">Add</button>
                            </span>
                            <span v-if="suggested.length" class="set-found">
                                <button v-for="path in suggested" :key="path" type="button" class="btn small" :disabled="closed" @click="form.add(path)">
                                    Add {{ path }}
                                </button>
                            </span>
                            <p v-if="errors.carry" id="team-path-error" class="tone-fail" role="alert">{{ errors.carry }}</p>
                        </td>
                        <td v-else-if="editable && row.key === 'verify.full_run'" class="set-value">
                            <select id="team-full-run" v-model="fullRun" class="field" :disabled="closed">
                                <option v-for="(name, value) in fullRunNames" :key="value" :value="value">{{ name }}</option>
                            </select>
                            <span v-if="!row.set && fullRun === team.fullRun" class="tag">default</span>
                        </td>
                        <td v-else class="set-value">{{ row.key === 'verify.full_run' ? fullRunNames[row.value as FullRun] : row.value }} <span v-if="!row.set" class="tag">default</span></td>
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
            <template v-if="editable">The branch template, the carried paths and <code>verify.full_run</code> are changed here; for another key, edit the file and commit it.</template>
            <template v-else>To change one, edit the file and commit it.</template>
        </p>
    </section>
</template>
