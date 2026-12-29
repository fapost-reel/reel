<script setup lang="ts">
/** The tracker of a folder that is being connected: whether its cards follow the runs, and what of it the commit has. */
import type { SetupPlace } from '../boardSetup'
import type { Plan } from '../connect'
import BoardText from './BoardText.vue'
import TeamDiff from './TeamDiff.vue'

defineProps<{
    plan: Plan
    /** What Reel made in a tracker for the folder, or asked for. */
    place?: SetupPlace | null
    /** Why no board can be set up now, as the setup said. */
    barred: string
}>()
defineEmits<{ set: []; leave: []; again: [] }>()
</script>

<!-- The names are the tracker's: interpolated only, never markup. -->
<template>
    <section aria-label="Tracker">
        <h2 class="queue-head">Tracker</h2>
        <div v-if="plan.board" class="cn-ask">
            <p>The cards of this board follow the runs of the project. It goes into the same commit, and no card moves until you allow it in the project’s settings after the merge.</p>
            <p><template v-if="plan.board.created">This makes</template><template v-else>This changes</template> <code>.reel/process.yaml</code>:</p>
            <TeamDiff :old="plan.board.old" :new="plan.board.new" />
            <BoardText :board="plan.board.board" />
            <span class="actions">
                <button type="button" class="btn" @click="$emit('set')">Change</button>
                <button type="button" class="btn" @click="$emit('leave')">Leave it out</button>
            </span>
        </div>
        <div v-else class="cn-ask">
            <p v-if="plan.described">This project describes a board already. Its settings open at it once the project is added, and no card moves until you allow it there.</p>
            <p v-else-if="plan.noBoard || barred" class="tone-fail" role="alert">No board can be connected with this folder now. {{ plan.noBoard || barred }}</p>
            <p v-else>The cards of a YouTrack board can follow the runs of this project.</p>
            <p v-if="place" class="c2">
                <template v-if="place.state === 'made'">Reel made {{ place.name }} ({{ place.short }}) at {{ place.address }} for this folder.</template>
                <template v-else>It is not known yet whether {{ place.name }} ({{ place.short }}) was made at {{ place.address }}. The setup asks about it.</template>
            </p>
            <template v-if="!plan.described">
                <button v-if="plan.noBoard || barred" type="button" class="btn" @click="$emit('again')">Look again</button>
                <button v-else type="button" class="btn" @click="$emit('set')">Set up a YouTrack board</button>
            </template>
        </div>
    </section>
</template>
