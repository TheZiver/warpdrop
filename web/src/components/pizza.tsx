/** A whole pizza reads as pizza even at 20px; a slice outline looks like a warning sign. */
export function Pizza({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
      <circle cx="12" cy="12" r="10" fill="var(--color-pizza-crust)" />
      <circle cx="12" cy="12" r="8.2" fill="var(--color-pizza-cheese)" />
      <circle cx="9" cy="9.5" r="1.6" fill="var(--color-pizza-tomato)" />
      <circle cx="15" cy="10" r="1.4" fill="var(--color-pizza-tomato)" />
      <circle cx="12" cy="14.8" r="1.6" fill="var(--color-pizza-tomato)" />
      <circle cx="7.8" cy="13.8" r="1" fill="var(--color-pizza-basil)" />
    </svg>
  )
}
