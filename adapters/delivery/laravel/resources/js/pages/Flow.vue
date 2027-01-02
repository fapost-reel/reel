<script setup lang="ts">
/** The page "Flow": which model each stage of a project runs on for this person. */
import { computed, ref } from 'vue'
import { useAction } from '../actions'
import { choicesOf } from '../choice'
import AppLayout from '../components/AppLayout.vue'
import Dropdown from '../components/Dropdown.vue'
import Icon from '../components/Icon.vue'
import ModelChoice from '../components/ModelChoice.vue'
import SettingRow from '../components/SettingRow.vue'
import type { FlowExecutor, FlowProps, FlowStage } from '../flow'
import { useSetting } from '../settings'
import { frameProps, useLive } from '../socket'
import type { Frame } from '../types'
import '../../css/settings.css'

const props = defineProps<Frame & { flow: FlowProps }>()

const address = (path: string) => '/projects/' + props.project.id + path
// The routes are read from git, so a refresh of the frame leaves them alone.
const connection = useLive({ project: props.project.id, run: () => '', request: () => ({ only: [...frameProps] }) })

const tab = ref<'routes' | 'process'>('routes')
// The longest of the common routes shows the most stages at once.
const classOf = ref(props.flow.routes.some((r) => r.class === 'T2') ? 'T2' : (props.flow.routes[0]?.class ?? ''))
const route = computed(() => props.flow.routes.find((r) => r.class === classOf.value) ?? props.flow.routes[0])
const open = ref('')
const stage = computed(() => route.value?.stages.find((s) => s.name === open.value && s.kind === 'stage'))
/** Whose the model is, in the words of the block. */
function owner(who: FlowStage['owner']): string {
    const own = route.value?.class === 'release' ? 'a release' : route.value?.class
    return { Reel: 'set by Reel', Project: 'set by the project', General: 'your general model', Every: 'your choice for every class', Class: 'your choice for ' + own, '': '' }[who]
}
const tabName = (kind: string) => (kind === 'release' ? 'Release' : kind || 'No class')
/** Which kinds of route a choice for every class does not reach. */
function apart(kinds: string[]): string {
    const names = kinds.map((k) => (k === 'release' ? 'a release' : k))
    const said = names.length > 1 ? names.slice(0, -1).join(', ') + ' and ' + names.at(-1) + ' have a choice of their own.' : names[0] + ' has a choice of its own.'
    return said.charAt(0).toUpperCase() + said.slice(1)
}
const said = (s: FlowStage) => (s.kind === 'gate' ? 'your yes' : s.kind === 'external' ? 'outside Reel' : s.kind === 'ship' ? 'by Reel itself' : s.executor.model)

const { busy, refusal, post } = useAction()
const refused = ref('')
/** Saves one choice; a zero executor takes it back. A choice of the class is for the route that is open. */
function save(what: 'general' | 'stage' | 'class' | 'conversations', name: string, e: FlowExecutor) {
    refused.value = ''
    const kind = what === 'class' ? { class: route.value?.class ?? '' } : {}
    post(address('/flow/model'), { for: what, ...kind, stage: name, runtime: e.runtime, provider: e.provider, model: e.model }, {
        onError: (errors) => (refused.value = errors.model ?? ''),
    })
}
const template = { runtime: 'claude-code', provider: 'subscription', model: '' }
const reset = () => post(address('/flow/reset'))

const depth = useSetting({ path: () => address('/settings/route_depth'), body: (value) => ({ value }), error: 'route_depth', stored: () => props.flow.depth })
const memory = useSetting({ path: () => address('/settings/conversations'), body: (value) => ({ value }), error: 'conversations', stored: () => props.flow.memory })
const fields = { depth: depth.value, memory: memory.value }
</script>

<template>
    <AppLayout :frame="$props" :connection="connection" section="flow">
        <template #title>
            <h1>Flow</h1>
            <div class="seg" role="group" aria-label="Show">
                <button type="button" :aria-pressed="tab === 'routes'" @click="tab = 'routes'">Routes</button>
                <button type="button" :aria-pressed="tab === 'process'" @click="tab = 'process'">Process</button>
            </div>
        </template>
        <div class="settings">
            <p class="set-note c3">On this Mac only, for {{ project.name }}. Holds from the next stage that starts. A running stage finishes on its model.</p>
            <p v-if="flow.broken" class="banner fails" role="alert">{{ flow.broken }}</p>
            <p v-if="refused || refusal" class="banner fails" role="alert">{{ refused || refusal }}</p>
            <section v-show="tab === 'routes'" aria-labelledby="flow-routes">
                <h2 id="flow-routes">Routes</h2>
                <p v-if="flow.problem" class="tone-fail" role="alert">{{ flow.problem }}</p>
                <template v-else>
                    <div class="seg" role="group" aria-label="Class of the task">
                        <button v-for="r in flow.routes" :key="r.class" type="button" :aria-pressed="r.class === route?.class" @click="(classOf = r.class), (open = '')">{{ tabName(r.class) }}</button>
                    </div>
                    <ol class="flow">
                        <li v-for="s in route?.stages ?? []" :key="s.name">
                            <div class="flow-block" :class="{ on: s.name === open, outside: s.kind !== 'stage' }">
                                <span class="flow-name">
                                    <button v-if="s.kind === 'stage'" type="button" class="row-button" :aria-expanded="s.name === open" @click="open = s.name === open ? '' : s.name">{{ s.name }}</button>
                                    <template v-else>{{ s.name }}</template>
                                </span>
                                <span class="flow-who c3">{{ said(s) }}</span>
                                <span v-if="s.name === 're-review'" class="flow-more">reads the repairs</span>
                                <span class="flow-foot"><span class="flow-said" :title="owner(s.owner)">{{ owner(s.owner) }}</span></span>
                            </div>
                            <Icon name="chevron" class="flow-arrow" />
                        </li>
                    </ol>
                    <div v-if="route?.unshown.length" class="flow-unshown">
                        <h3>Also chosen for {{ route.class === 'release' ? 'a release' : route.class }}, not in the route shown</h3>
                        <div v-for="u in route.unshown" :key="u.name" class="model-choice">
                            <span>{{ u.name }}</span>
                            <span class="c3">{{ u.executor.model }}</span>
                            <button type="button" class="btn" :disabled="busy" @click="save('class', u.name, template)">Use the template</button>
                        </div>
                    </div>
                    <div v-if="stage" :key="stage.name" class="flow-choice">
                        <h3>{{ stage.name }}</h3>
                        <div v-if="route?.class" class="flow-choice" role="group" aria-labelledby="flow-here">
                            <h4 id="flow-here">{{ route.class === 'release' ? 'Only in a release' : 'Only in ' + route.class }}</h4>
                            <ModelChoice id="here" :providers="flow.providers" :current="stage.here" :running="stage.executor" :placeholder="stage.executor.model + ', ' + owner(stage.owner)" :disabled="busy" @choose="save('class', stage.name, $event)" />
                            <button v-if="stage.here" type="button" class="btn" :disabled="busy" @click="save('class', stage.name, template)">Use the template</button>
                        </div>
                        <div class="flow-choice" role="group" :aria-labelledby="route?.class ? 'flow-every' : undefined">
                            <h4 v-if="route?.class" id="flow-every">In every class</h4>
                            <ModelChoice id="stage" :providers="flow.providers" :current="stage.chosen ? stage.every : null" :running="stage.every" :placeholder="stage.every.model + ', ' + owner(stage.everyOwner)" :disabled="busy" @choose="save('stage', stage.name, $event)" />
                            <button v-if="stage.chosen" type="button" class="btn" :disabled="busy" @click="save('stage', stage.name, template)">Use the template</button>
                            <p v-if="stage.classes.length" class="set-note c3">{{ apart(stage.classes) }}</p>
                        </div>
                        <p class="set-note c3">
                            <template v-if="route?.class">A choice for one class or for a release comes before the choice for every class.</template>
                            <template v-else>The choice holds in every route that has this stage.</template>
                            <template v-if="flow.general"> Your general model on the tab Process holds for stages with no choice of their own, over the model the project names.</template>
                        </p>
                    </div>
                </template>
            </section>
            <section v-show="tab === 'process'" aria-labelledby="flow-process">
                <h2 id="flow-process">Process</h2>
                <table class="set-table">
                    <tbody>
                        <SettingRow name="General model">
                            <ModelChoice id="general" :providers="flow.providers" :current="flow.general" placeholder="Each stage’s own" :disabled="busy" @choose="save('general', '', $event)" />
                            <button v-if="flow.general" type="button" class="btn" :disabled="busy" @click="save('general', '', template)">Use the template</button>
                            <template #means>For every stage with no choice of its own. It holds even over a model the project names for one stage.</template>
                        </SettingRow>
                        <SettingRow name="Conversations model">
                            <ModelChoice id="talk" :providers="flow.providers" :current="flow.conversations" :placeholder="flow.classify.model ? 'As classify: ' + flow.classify.model : undefined" :disabled="busy" @choose="save('conversations', '', $event)" />
                            <button v-if="flow.conversations" type="button" class="btn" :disabled="busy" @click="save('conversations', '', template)">Use the template</button>
                            <template #means>For talks about the project and about a new task. A talk about a step stays on that step’s model.</template>
                        </SettingRow>
                        <SettingRow name="Route depth" field="set-depth" :refusal="depth.refusal()">
                            <Dropdown id="set-depth" v-model="fields.depth.value" :options="choicesOf({ full: 'Full', lean: 'Lean' })" :disabled="depth.busy.value" @change="depth.save()" />
                            <template #means>How much of its route a task takes unless it says so itself. Lean leaves out the plan of a T2 task.</template>
                        </SettingRow>
                        <SettingRow name="Conversations" field="set-conversations" :refusal="memory.refusal()">
                            <Dropdown id="set-conversations" v-model="fields.memory.value" :options="choicesOf({ one: 'One for the whole task', new: 'A new one every time' })" :disabled="memory.busy.value" @change="memory.save()" />
                            <template #means>
                                What the agent you talk with remembers. One for the whole task: the talk about the new task, its design and every
                                later stage goes on as one, and Reel keeps what was said on this Mac until the task is over. A new one every
                                time: it knows only what you agreed on before, and nothing said is kept.
                            </template>
                        </SettingRow>
                    </tbody>
                </table>
                <div class="actions">
                    <button type="button" class="btn" :disabled="busy" @click="reset">Take back all my models</button>
                </div>
            </section>
        </div>
    </AppLayout>
</template>
