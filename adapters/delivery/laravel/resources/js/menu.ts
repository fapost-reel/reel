/** One row of a menu: it does something, or leads somewhere. */
export interface MenuItem {
    name: string
    act?: () => void
    href?: string
    danger?: boolean
    disabled?: boolean
}
