<script setup lang="ts">
/** What a release says of itself, as text: a line that begins with "- " is an item, an indented one goes on with it, any other is a paragraph. */
import { computed } from 'vue'

const props = defineProps<{ text: string }>()

const parts = computed(() => {
    const out: { list: boolean; lines: string[] }[] = []
    for (const line of props.text.split('\n')) {
        if (!line.trim()) continue
        const list = line.startsWith('- ')
        const last = out.at(-1)
        if (/^\s/.test(line) && last?.list) last.lines[last.lines.length - 1] += ' ' + line.trim()
        else if (list && last?.list) last.lines.push(line.slice(2))
        else out.push({ list, lines: [list ? line.slice(2) : line] })
    }
    return out
})
</script>

<template>
    <div class="release-notes">
        <template v-for="(part, i) in parts" :key="i">
            <ul v-if="part.list">
                <li v-for="(line, j) in part.lines" :key="j">{{ line }}</li>
            </ul>
            <p v-else>{{ part.lines[0] }}</p>
        </template>
    </div>
</template>
