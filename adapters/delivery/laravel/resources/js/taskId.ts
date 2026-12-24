// The id Reel suggests for a new task, made of its title: it names the folder and the branch.

// Russian and Ukrainian. A letter the two read differently takes the Russian reading.
const latin: Record<string, string> = {
    а: 'a', б: 'b', в: 'v', г: 'g', ґ: 'g', д: 'd', е: 'e', ё: 'e', є: 'ye', ж: 'zh', з: 'z', и: 'i', і: 'i', ї: 'yi',
    й: 'y', к: 'k', л: 'l', м: 'm', н: 'n', о: 'o', п: 'p', р: 'r', с: 's', т: 't', у: 'u', ў: 'u', ф: 'f', х: 'kh',
    ц: 'ts', ч: 'ch', ш: 'sh', щ: 'shch', ъ: '', ы: 'y', ь: '', э: 'e', ю: 'yu', я: 'ya',
}
const longest = 60

export function taskId(title: string): string {
    const id = title
        .normalize('NFC')
        .toLowerCase()
        // An apostrophe stands inside a word.
        .replace(/['’ʼ]/g, '')
        // Before the marks go: without them й, ё and ї would read as other letters.
        .replace(/[\u0400-\u04ff]/g, (letter) => latin[letter] ?? letter)
        .normalize('NFD')
        .replace(/\p{M}/gu, '')
        .replace(/[^a-z0-9]+/g, '-')
        .replace(/^-|-$/g, '')
    return cut(id)
}

// The number stays as the tracker writes it: the project's pattern reads it off the id.
export function issueTaskId(number: string, title: string): string {
    const name = taskId(title)
    return cut(name ? number + '-' + name : number)
}

function cut(id: string): string {
    if (id.length <= longest) return id
    // Cut before the last word that does not fit whole.
    const end = id.lastIndexOf('-', longest)
    return id.slice(0, end > 0 ? end : longest)
}
