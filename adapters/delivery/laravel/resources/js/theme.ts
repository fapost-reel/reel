import { ref } from 'vue'

/** The colours of the pages: as the system has them, or one of the two whatever it has. */
export type Theme = 'system' | 'light' | 'dark'
const place = 'reel.theme'
const known = (value: unknown): Theme => (value === 'light' || value === 'dark' ? value : 'system')

/** The choice of this browser. It is changed by setTheme alone. */
export const theme = ref<Theme>('system')

/** The dark colours stand once, in tokens.css, under a question to the system. Found here, the question can be answered for it. */
let dark: CSSMediaRule[] | undefined
function darkRules(): CSSMediaRule[] {
    if (dark?.length) return dark
    dark = []
    for (const sheet of document.styleSheets) {
        let rules: CSSRuleList
        try {
            rules = sheet.cssRules
        } catch {
            continue // A browser extension's sheet, which is not ours to read.
        }
        for (const rule of rules) if ('media' in rule && /prefers-color-scheme:\s*dark/.test((rule as CSSMediaRule).media.mediaText)) dark.push(rule as CSSMediaRule)
    }
    return dark
}

function show(to: Theme) {
    for (const rule of darkRules()) rule.media.mediaText = to === 'system' ? '(prefers-color-scheme: dark)' : to === 'dark' ? 'all' : 'not all'
    // The browser's own parts, such as scrollbars, follow.
    document.documentElement.style.colorScheme = to === 'system' ? '' : to
    theme.value = to
}

export function setTheme(to: Theme) {
    show(to)
    try {
        localStorage.setItem(place, to)
    } catch { /* It holds until the page is closed. */ }
}

/** Before the first page is drawn, so that no other colours are seen first. */
export function startTheme() {
    try {
        show(known(localStorage.getItem(place)))
    } catch { /* Nothing is kept: as the system. */ }
    // Another tab of the same Reel.
    window.addEventListener('storage', (event) => event.key === place && show(known(event.newValue)))
}
