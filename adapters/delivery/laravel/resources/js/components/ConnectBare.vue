<script setup lang="ts">
import { computed } from 'vue'
import type { Plan } from '../connect'
import TeamDiff from './TeamDiff.vue'

/**
 * What connecting a folder that never had Jig would put into it. A yes is asked for every file of the
 * commit, so each opens whole, and a changed one with its difference. A project's own words are
 * interpolated only, never markup.
 */
const props = defineProps<{ name: string; plan: Plan; moved: boolean; request: string; refusal: string; busy: boolean; add: boolean; adding: boolean; unavailable: string; proposed: boolean }>()
const emit = defineEmits<{ connect: [yes: string[]]; add: []; read: []; documents: [] }>()

const short = (hash: string) => hash.slice(0, 7)
/** Whether there is a document an agent could write. */
const toRead = computed(() => props.plan.blank.length > 0)
const checks = computed(() => props.plan.profiles.filter((p) => p.because))
const keptConfig = computed(() => props.plan.kept.includes('.ai/config.yaml'))

const kinds: { start: string[]; says: string }[] = [
    { start: ['.ai/knowledge/'], says: '' },
    { start: ['.ai/config.yaml', '.ai/profiles/'], says: '' },
    { start: ['.reel/'], says: 'Reel’s usual routes, the project’s own differences go here later, and the record that Reel is connected.' },
    { start: ['.claude/', '.agents/', '.codex/', '.mcp.json'], says: 'How Claude Code and Codex reach Reel’s tools in this project.' },
    { start: [''], says: 'Where agents find Reel and the knowledge, and what git passes over.' },
]
/** The added files by what they are for, each in the first kind that names it. */
const groups = computed(() => {
    const left = [...props.plan.added]
    return kinds.map(({ start, says }) => {
        const files = left.filter((f) => start.some((s) => f.path.startsWith(s)))
        for (const f of files) left.splice(left.indexOf(f), 1)
        return { says, files, about: start[0] }
    }).filter((g) => g.files.length)
})
const changes: Record<string, string> = {
    'AGENTS.md': 'A section about Reel and where the knowledge is, between two markers.',
    '.gitignore': 'Tasks, the queue and personal settings stay on each Mac.',
    '.mcp.json': 'Reel’s tools, beside yours.',
    '.codex/config.toml': 'Reel’s tools, beside yours.',
}
</script>

<template>
    <div class="content">
        <p v-if="moved" class="banner unsure" role="alert">The plan changed since you saw it. Nothing was changed. This is the new one.</p>
        <div class="cn-lead">
            <h2>{{ name }}</h2>
            <p>There is no Jig here. Reel adds the files below in one commit on a new branch, <code>{{ plan.branch }}</code>, made from <code>{{ plan.on }}</code> at <code>{{ short(plan.base) }}</code>. It holds once your team merges it.</p>
            <p class="c2">
                <template v-if="plan.uncommitted">Files with uncommitted work: {{ plan.uncommitted }}. They stay as they are and are not in the commit. </template>
                <button v-if="add" type="button" class="cn-link" :disabled="busy || adding" @click="emit('add')">{{ adding ? 'Adding' : 'Add it without changing it' }}</button>
            </p>
        </div>
        <slot />
        <section aria-label="Is added">
            <h2 class="queue-head">Is added <span class="c3">{{ plan.added.length }}</span></h2>
            <ul>
                <li v-for="g in groups" :key="g.files[0]!.path" class="cn-row">
                    <div>
                        <details v-for="f in g.files" :key="f.path" class="cn-file">
                            <summary><code>{{ f.path }}</code></summary>
                            <p v-if="!f.content" class="c2">It is empty.</p>
                            <pre v-else tabindex="0">{{ f.content }}</pre>
                        </details>
                    </div>
                    <p v-if="g.about === '.ai/knowledge/'" class="c2">What every agent is told about the project. {{ toRead ? 'An agent reads the code and proposes the texts, you accept them in the next step. What you leave out stays the empty form shown here.' : 'Each is added as Jig’s empty form.' }}</p>
                    <p v-else-if="g.about !== '.ai/config.yaml'" class="c2">{{ g.says }}</p>
                    <p v-else class="c2">
                        <template v-if="keptConfig">The project’s own <code>.ai/config.yaml</code> stays.</template>
                        <template v-else>
                            Main branch <b>{{ plan.on }}</b>.
                            <template v-for="p in checks" :key="p.name"> Checks for <b>{{ p.name }}</b>, because of <code>{{ p.because }}</code>.</template>
                            <template v-if="!checks.length"> No checks of a known kind were found.</template>
                        </template>
                    </p>
                </li>
            </ul>
        </section>
        <section v-if="plan.changed.length" aria-label="Is changed">
            <h2 class="queue-head">Is changed <span class="c3">{{ plan.changed.length }}</span><span class="c2 queue-note">Lines are added, yours stay.</span></h2>
            <ul>
                <li v-for="f in plan.changed" :key="f.path" class="cn-row">
                    <div>
                        <details class="cn-file">
                            <summary><code>{{ f.path }}</code></summary>
                            <TeamDiff :old="f.was" :new="f.now" />
                        </details>
                    </div>
                    <p class="c2">{{ changes[f.path] }}</p>
                </li>
            </ul>
        </section>
        <section v-if="plan.kept.length" aria-label="Stays as it is">
            <h2 class="queue-head">Stays as it is <span class="c3">{{ plan.kept.length }}</span><span class="c2 queue-note">The project has these already; Reel writes over none.</span></h2>
            <ul>
                <li v-for="path in plan.kept" :key="path" class="cn-row"><div><code>{{ path }}</code></div></li>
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
            <p class="c2" role="status">{{ busy ? 'Making the commit' : proposed ? 'The documents an agent proposed wait in the next step.' : toRead ? 'An agent reads the code in a copy, with your Claude subscription. How many tokens it takes is not known beforehand.' : 'Your folder stays as it is: the commit goes to the new branch.' }}</p>
            <p v-if="toRead && !proposed && unavailable" class="c3">{{ unavailable }}</p>
        </div>
        <div class="actions">
            <button v-if="proposed" type="button" class="btn primary" @click="emit('documents')">To the documents</button>
            <button v-else-if="!toRead" type="button" class="btn primary" :disabled="busy || adding" @click="emit('connect', [])">{{ busy ? 'Connecting' : 'Connect' }}</button>
            <template v-else>
                <button type="button" class="btn" :disabled="busy || adding" @click="emit('connect', [])">{{ busy ? 'Connecting' : 'Connect without it' }}</button>
                <button type="button" class="btn primary" :disabled="busy || adding || !!unavailable" @click="emit('read')">Read the code</button>
            </template>
        </div>
    </div>
</template>
