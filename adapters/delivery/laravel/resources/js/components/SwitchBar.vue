<script setup lang="ts">
/** Under the header of every page: a switch that waits or is under way, and a build that did not start. */
import { Link } from '@inertiajs/vue3'
import { moment } from '../format'
import { called, useSwitching } from '../switching'
import Icon from './Icon.vue'

const { switching, busy, refusal, press } = useSwitching()
</script>

<template>
    <template v-if="switching?.managed">
        <div role="status">
            <div v-if="switching.phase === 'waiting'" class="banner quiet">
                <Icon name="pause" />
                <span class="banner-text">
                    <b v-if="switching.waitsFor?.length">
                        Reel switches to {{ called(switching.target, switching.versions) }} when
                        <template v-for="(w, i) in switching.waitsFor" :key="w.run">{{ i ? ' and ' : '' }}<Link :href="'/projects/' + w.project + '/runs/' + w.run">{{ w.task }}</Link></template>
                        {{ switching.waitsFor.length > 1 ? 'end or wait for you.' : 'ends or waits for you.' }}
                    </b>
                    <b v-else>Reel switches to {{ called(switching.target, switching.versions) }} when what is under way has ended.</b>
                    Until then no new run starts.
                </span>
                <button type="button" class="btn" :disabled="busy" @click="press('/reel/cancel')">Do not switch</button>
            </div>
            <p v-else-if="switching.phase === 'stopping'" class="banner quiet">
                <Icon name="pause" /><span class="banner-text">Reel is switching to {{ called(switching.target, switching.versions) }}. It opens its page again by itself.</span>
            </p>
        </div>
        <div v-if="switching.failed && !switching.phase" class="banner fails" role="alert">
            <Icon name="failed" class="tone-fail" />
            <span class="banner-text">
                <b v-if="switching.failed.fell">{{ called(switching.failed.commit, switching.versions) }} did not work, so Reel went back to {{ called(switching.current, switching.versions) }}.</b>
                <b v-else>{{ called(switching.failed.commit, switching.versions) }} did not start, so {{ called(switching.current, switching.versions) }} goes on.</b>
                {{ moment(switching.failed.at) }}: {{ switching.failed.why.replace(/\.$/, '') }}.
                {{ switching.failed.fell ? 'Your records and the work done since are kept. Reel does not take that build again by itself.' : 'Your records are as they were before the switch.' }}
            </span>
            <button type="button" class="btn" :disabled="busy" @click="press('/reel/dismiss')">Close</button>
        </div>
        <div v-if="refusal || (switching.problem && !switching.failed && !switching.phase)" class="banner fails" role="alert">
            <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ refusal || switching.problem }}</span>
            <button type="button" class="btn" :disabled="busy" @click="press('/reel/dismiss')">Close</button>
        </div>
    </template>
</template>
