<script setup lang="ts">
import { computed, reactive } from 'vue'
import type { Plan } from '../connect'
import TeamDiff from './TeamDiff.vue'
import '../../css/settings.css'

/**
 * What one commit would change, and a yes to each file a person edited. The parent makes a new one
 * of this for every plan it is shown, so no yes outlives its plan. A project's own words are
 * interpolated only, never markup.
 */
const props = defineProps<{ name: string; plan: Plan; moved: boolean; request: string; refusal: string; busy: boolean; add: boolean; adding: boolean }>()
const emit = defineEmits<{ connect: [yes: string[]]; add: [] }>()

const yes = reactive(new Set<string>())
const left = computed(() => props.plan.questions.filter((q) => !yes.has(q.id)).length)
const tick = (id: string, on: boolean) => void (on ? yes.add(id) : yes.delete(id))
const short = (hash: string) => hash.slice(0, 7)
const gone = computed(() => props.plan.goes.reduce((sum, g) => sum + (g.count || 1), 0) + props.plan.cleared.length)
const comes = computed(() => props.plan.comes.length)
const lookAt = computed(() => props.plan.mentions.length + props.plan.openTasks.length)

function connect() {
    if (!left.value) emit('connect', [...yes])
}
</script>

<template>
    <div class="content">
        <p v-if="moved" class="banner unsure" role="alert">The plan changed since you saw it. Nothing was changed. This is the new one: answer anew.</p>
        <div class="cn-lead">
            <h2>{{ name }}</h2>
            <p>Jig {{ plan.jig }} runs this project. Reel takes its place in one commit on a new branch, <code>{{ plan.branch }}</code>, made from <code>{{ plan.on }}</code> at <code>{{ short(plan.base) }}</code>.</p>
            <p><b>Once it is merged, Jig stops working for everyone in the project.</b> Whoever works on it with an agent then needs Reel. Finish what is started in Jig before the merge.</p>
            <p class="c2">Knowledge, specifications, tasks, the queue, <code>.ai/config.yaml</code> and the check profiles stay as they are.</p>
            <p v-if="plan.uncommitted" class="c2">Files with uncommitted changes: {{ plan.uncommitted }}. They stay as they are.</p>
        </div>
        <section v-if="plan.questions.length" aria-label="Changed by hand">
            <h2 class="queue-head">Changed by hand <span class="c3">{{ plan.questions.length }}</span><span class="c2 queue-note">Each goes only with your yes, and stays in the history.</span></h2>
            <div v-for="q in plan.questions" :key="q.id" class="cn-ask">
                <p><code>{{ q.path }}</code>: {{ q.what }}.</p>
                <p v-if="q.binary" class="c2">It is no text, so it is not shown here.</p>
                <p v-else-if="!q.now" class="c2">It is empty now.</p>
                <template v-else>
                    <p v-if="q.unknown" class="c2">How it was installed is not known here. It holds now:</p>
                    <TeamDiff :old="q.was" :new="q.now" />
                </template>
                <label class="cn-tick"><input type="checkbox" :checked="yes.has(q.id)" :disabled="busy" @change="tick(q.id, ($event.target as HTMLInputElement).checked)" />Let it go<span class="sr">: {{ q.path }}</span></label>
            </div>
        </section>
        <section aria-label="Goes">
            <h2 class="queue-head">Goes <span class="c3">{{ gone }}</span></h2>
            <ul>
                <li v-if="plan.goes.length" class="cn-row">
                    <div><code v-for="g in plan.goes" :key="g.path">{{ g.path }}<template v-if="g.count"> ({{ g.count }})</template></code></div>
                    <p class="c2">Jig’s scripts, skills, templates and list of files.</p>
                </li>
                <li v-if="plan.cleared.length" class="cn-row">
                    <div><code v-for="path in plan.cleared" :key="path">{{ path }}</code></div>
                    <p class="c2">Jig’s hooks. Your other settings stay.</p>
                </li>
            </ul>
        </section>
        <section aria-label="Comes">
            <h2 class="queue-head">Comes <span class="c3">{{ comes }}</span></h2>
            <ul>
                <li class="cn-row">
                    <div><code v-for="path in plan.comes" :key="path">{{ path }}</code></div>
                    <p class="c2">How agents reach Reel’s tools, Reel’s section in place of Jig’s, and the record that Reel is connected.</p>
                </li>
            </ul>
        </section>
        <section v-if="lookAt || plan.notes.length || plan.ownHooks" aria-label="To look at">
            <h2 class="queue-head">To look at</h2>
            <ul>
                <li v-for="path in plan.mentions" :key="'m' + path" class="cn-row">
                    <div><code>{{ path }}</code></div>
                    <p class="c2">Still calls <code>.ai/scripts/jig</code>, which will be gone. Reel does not change it.</p>
                </li>
                <li v-if="plan.openTasks.length" class="cn-row">
                    <div><code v-for="task in plan.openTasks" :key="task">{{ task }}</code></div>
                    <p class="c2">Open tasks of Jig on this Mac. Finish them before the merge, or start them anew in Reel.</p>
                </li>
                <li v-for="note in plan.notes" :key="'n' + note" class="cn-row">
                    <div></div>
                    <p class="c2">{{ note }}</p>
                </li>
                <li v-if="plan.ownHooks" class="cn-row">
                    <div><code>.claude/settings.local.json</code></div>
                    <p class="c2">Your own settings call Jig’s scripts. No commit takes that out: remove it by hand.</p>
                </li>
            </ul>
        </section>
        <section v-if="plan.unpushed.length" aria-label="Not pushed">
            <h2 class="queue-head">Not pushed <span class="c3">{{ plan.unpushed.length }}</span><span class="c2 queue-note">No {{ request }} is opened until {{ plan.on }} is pushed.</span></h2>
            <ul>
                <li v-for="c in plan.unpushed" :key="c.hash" class="cn-row"><div><code>{{ short(c.hash) }}</code></div><p>{{ c.title }}</p></li>
            </ul>
        </section>
    </div>
    <div class="cn-bar">
        <div>
            <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
            <p class="c2" role="status">{{ busy ? 'Making the commit' : left ? `Answer for each changed file first: ${left} left.` : 'Your folder stays as it is: the commit goes to the new branch.' }}</p>
        </div>
        <div class="actions">
            <button v-if="add" type="button" class="btn" :disabled="busy || adding" @click="emit('add')">{{ adding ? 'Adding' : 'Add without changing it' }}</button>
            <button type="button" class="btn primary" :disabled="busy || adding || left > 0" @click="connect">{{ busy ? 'Connecting' : 'Connect' }}</button>
        </div>
    </div>
</template>
