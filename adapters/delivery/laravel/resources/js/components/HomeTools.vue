<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ask, useAction } from '../actions'
import SettingRow from './SettingRow.vue'

/** The versions of Node, Python and PHP in the person's home folder, and which of them the project's runs may read. */
const props = defineProps<{ address: string }>()

interface Manager {
    name: string
    program: string
    folder: string
    versions: string[]
    chosen: string
    problem: string
}

const managers = ref<Manager[] | null>(null)
const unread = ref('')
/** What the fields show: a refused choice returns to the one that holds. */
const shown = ref<Record<string, string>>({})
async function read() {
    try {
        const got = await ask<{ managers: Manager[]; error: string }>(props.address + '/settings/home_tools')
        // An answer of another shape is one that could not be read.
        if (!Array.isArray(got?.managers)) throw new Error('not the tools')
        managers.value = got.managers
        shown.value = Object.fromEntries(got.managers.map((m) => [m.name, m.chosen]))
        unread.value = got.error
    } catch {
        // Unknown is not "none is allowed".
        managers.value = null
        unread.value = 'The tools of your home folder could not be read. Reload the page to try again.'
    }
}
onMounted(read)

const { busy, refusal, post } = useAction()
const refused = ref('')
function choose(m: Manager) {
    refused.value = m.name
    post(props.address + '/settings/home_tools', { manager: m.name, version: shown.value[m.name] }, { onFinish: read })
}
const gone = (m: Manager) => m.chosen !== '' && !m.versions.includes(m.chosen)
</script>

<template>
    <section class="home-tools" aria-labelledby="home-tools">
        <h2 id="home-tools">Tools in your home folder</h2>
        <p v-if="unread" class="tone-fail" role="alert">{{ unread }}</p>
        <p v-if="!managers && !unread" class="c2" role="status">Looking for versions</p>
        <template v-if="managers && !(unread && !managers.length)">
            <p v-if="!managers.length" class="c2">
                None found. If you keep Node with nvm, Python with pyenv or PHP with Laravel Herd, their versions stand here for you to choose from.
            </p>
            <template v-else>
                <p class="set-note c3">
                    Runs of this project cannot read your home folder, but for Claude Code itself and the modules Go has downloaded. A version you
                    choose here opens to them too: to the agent, its conversations and the checks.
                </p>
                <table class="set-table">
                    <tbody>
                        <SettingRow v-for="m in managers" :key="m.name" :name="m.program" :field="'home-' + m.name" :refusal="refused === m.name ? refusal : ''">
                            <select :id="'home-' + m.name" v-model="shown[m.name]" class="field" :disabled="busy" @change="choose(m)">
                                <option value="">Not allowed</option>
                                <option v-if="gone(m)" :value="m.chosen">{{ m.chosen }}, not there now</option>
                                <option v-for="version in m.versions" :key="version" :value="version">{{ version }}</option>
                            </select>
                            <template #means>
                                From {{ m.name }}, in <code>{{ m.folder }}</code>.
                                <span v-if="gone(m)" class="tone-fail">Reel starts no run until you choose another version, or none.</span>
                                <span v-if="m.problem" class="tone-fail">{{ m.problem }}.</span>
                            </template>
                        </SettingRow>
                    </tbody>
                </table>
                <p class="c2 set-note">
                    Reading only, and only the programs and libraries of that version, packages you installed into it included; of a PHP of Herd's, that
                    one program and nothing beside it. Files with the usual names of logins, such as <code>.npmrc</code>, stay closed; whatever else lies in
                    a version can be read. The project's files cannot turn this on or change the version. A change
                    holds from the next step of a run and the next conversation; what already goes on keeps what it began with.
                </p>
            </template>
        </template>
    </section>
</template>
