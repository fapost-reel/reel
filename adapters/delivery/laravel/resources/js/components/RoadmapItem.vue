<script setup lang="ts">
import { computed, ref } from 'vue'
import { why, word, type Item, type Spec } from '../specs'
import CopyId from './CopyId.vue'
import Status from './Status.vue'

const props = defineProps<{ spec: Spec; item: Item }>()

const because = computed(() => why(props.spec, props.item))
/** The goal stands in two lines until it is pressed. */
const whole = ref(false)
const wave = computed(() => (!props.spec.hasWaves ? '' : props.item.wave < 0 ? 'in no wave' : 'wave ' + props.item.wave))
</script>

<template>
    <li class="item">
        <div>
            <b>{{ item.title }}</b>
            <p v-if="item.task || wave" class="c3"><code v-if="item.task">{{ item.task }}</code><CopyId v-if="item.task" :id="item.task" :key="item.task" /><template v-if="item.task && wave"> · </template>{{ wave }}</p>
            <button v-if="item.goal" type="button" class="goal c2" :class="{ whole }" :aria-expanded="whole" @click="whole = !whole">{{ item.goal }}</button>
        </div>
        <Status :said="word(item)" />
        <p class="why c2">{{ because }}</p>
    </li>
</template>
