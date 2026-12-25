// Which line this Reel is. Stable says nothing of itself; next marks its pages.

/** The mark of next: the commit it was built from, "" for a build that carries none. Null in stable. */
export function nextLine(): { commit: string } | null {
    const meta = document.querySelector<HTMLMetaElement>('meta[name="reel-line"][content="next"]')
    return meta && { commit: meta.dataset.commit ?? '' }
}
