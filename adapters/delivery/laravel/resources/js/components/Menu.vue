<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import type { MenuItem } from '../menu'
import Icon from './Icon.vue'

/** What can be done with one thing, behind three dots. `label` names the thing for a screen reader. */
const props = defineProps<{ items: MenuItem[]; label: string }>()

const open = ref(false)
const box = ref<HTMLElement>()
const opener = ref<HTMLButtonElement>()
/** Laid over the page, or a list that scrolls would cut it off. */
const place = ref<Record<string, string>>({})
const rows = () => Array.from(box.value?.querySelectorAll<HTMLElement>('[role="menuitem"]:not([disabled])') ?? [])

async function show() {
    const at = opener.value!.getBoundingClientRect()
    const under = window.innerHeight - at.bottom > props.items.length * 40 + 24
    place.value = {
        right: Math.max(8, document.documentElement.clientWidth - at.right) + 'px',
        ...(under ? { top: at.bottom + 4 + 'px' } : { bottom: window.innerHeight - at.top + 4 + 'px' }),
    }
    open.value = true
    await nextTick()
    rows()[0]?.focus({ preventScroll: true })
}
function hide(back = true) {
    if (!open.value) return
    open.value = false
    if (back) opener.value?.focus()
}
function choose(item: MenuItem) {
    hide()
    item.act?.()
}
function key(event: KeyboardEvent) {
    if (!open.value) return
    const all = rows()
    const at = all.indexOf(document.activeElement as HTMLElement)
    if (event.key === 'ArrowDown') all[(at + 1) % all.length]?.focus()
    else if (event.key === 'ArrowUp') all[(at - 1 + all.length) % all.length]?.focus()
    else if (event.key === 'Home') all[0]?.focus()
    else if (event.key === 'End') all.at(-1)?.focus()
    // This menu alone closes, not what it stands in.
    else if (event.key === 'Escape') event.stopPropagation(), hide()
    else if (event.key === 'Tab') return hide(false)
    else return
    event.preventDefault()
}
const press = (event: Event) => !box.value?.contains(event.target as Node) && hide(false)
const scrolled = (event: Event) => !box.value?.contains(event.target as Node) && hide(false)
const resized = () => hide(false)
onMounted(() => {
    document.addEventListener('pointerdown', press)
    document.addEventListener('scroll', scrolled, true)
    window.addEventListener('resize', resized)
})
onBeforeUnmount(() => {
    document.removeEventListener('pointerdown', press)
    document.removeEventListener('scroll', scrolled, true)
    window.removeEventListener('resize', resized)
})
</script>

<template>
    <span v-if="items.length" ref="box" class="menu" @keydown="key">
        <button ref="opener" type="button" class="btn ghost small menu-button" aria-haspopup="menu" :aria-expanded="open" :aria-label="'More of ' + label" title="More" @click="open ? hide() : show()"><Icon name="more" /></button>
        <span v-if="open" class="menu-list" role="menu" :aria-label="label" :style="place">
            <template v-for="item in items" :key="item.name">
                <Link v-if="item.href" role="menuitem" tabindex="-1" class="menu-row" :href="item.href" @click="hide(false)">{{ item.name }}</Link>
                <button v-else type="button" role="menuitem" tabindex="-1" class="menu-row" :class="{ danger: item.danger }" :disabled="item.disabled" @click="choose(item)">{{ item.name }}</button>
            </template>
        </span>
    </span>
</template>
