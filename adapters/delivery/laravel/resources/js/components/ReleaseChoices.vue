<script setup lang="ts">
import type { Choice } from '../release'

/** What the project shows of how it releases in two ways, or none: ready answers, nothing to type. */
defineProps<{ choices: Choice[]; picked: Record<string, string> }>()
defineEmits<{ pick: [id: string, value: string] }>()
</script>

<template>
    <div v-for="c in choices" :key="c.id" class="rel-choices">
        <p><b>{{ c.text }}</b></p>
        <ol class="options">
            <li v-for="o in c.options" :key="o.value">
                <button type="button" class="option" :aria-pressed="picked[c.id] === o.value" @click="$emit('pick', c.id, o.value)"><span>{{ o.label }}</span></button>
            </li>
        </ol>
    </div>
</template>
