<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { useForge } from '../forge'
import { duration } from '../format'
import { link } from '../knowledge'
import { turns } from '../review'
import { outsideStatus } from '../status'
import type { OpenPull } from '../types'
import CopyId from './CopyId.vue'
import ReviewRounds from './ReviewRounds.vue'
import Status from './Status.vue'

/** The pull requests of the project's runs that are open: whose turn each is, what waits outside and the rounds. */
defineProps<{ pulls: OpenPull[]; clock: number; address: string }>()
const forge = useForge()
const number = (url: string) => forge.value.sigil + url.split('/').at(-1) + ' on ' + forge.value.service
</script>

<template>
    <section :aria-label="'Your ' + forge.request + 's'">
        <h2>Your {{ forge.request }}s</h2>
        <p v-if="!pulls.length" class="c2">No {{ forge.request }} of a run is open</p>
        <ul v-else class="pulls">
            <li v-for="p in pulls" :key="p.url">
                <ReviewRounds class="pull" :review="p.review" :clock="clock" :aria-label="p.task">
                    <div class="pull-head">
                        <h3><Link :href="address + '/runs/' + p.run">{{ p.task }}</Link></h3>
                        <CopyId :id="p.task" />
                        <a v-if="link(p.url)" :href="p.url" target="_blank" rel="noopener">{{ number(p.url) }}</a>
                        <span class="c2">{{ turns(p.review, clock, forge.Service).join(' · ') }}</span>
                    </div>
                    <p v-for="w in p.waits" :key="w.name" class="pull-wait"><Status :said="outsideStatus(w)" wordless />{{ w.name }} waits outside for {{ duration(Math.max(0, clock - Date.parse(w.span!.from))) }}</p>
                </ReviewRounds>
            </li>
        </ul>
    </section>
</template>
