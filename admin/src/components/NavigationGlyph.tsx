const paths: Record<string, string> = {
  "/dashboard": "M3 3h8v8H3z M15 3h6v5h-6z M15 12h6v9h-6z M3 15h8v6H3z",
  Analysis: "M3 20h18 M5 16l5-6 4 3 6-9",
  Activity: "M2 12h5l3-7 4 14 3-7h5",
  Product: "M12 3l9 5-9 5-9-5z M3 12l9 5 9-5 M3 16l9 5 9-5",
  Operations: "M12 3l8 3v6c0 5-4 8-8 10-4-2-8-5-8-10V6z M8 12l3 3 5-6",
  Administration:
    "M12 3l2 3 4 1 1 4 2 2-3 3-1 4h-5l-3 1-3-4-3-2 2-4 1-4 4-1z M9 12a3 3 0 1 0 6 0 3 3 0 0 0-6 0",
};
export function NavigationGlyph({ name }: { name: string }) {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
      className="size-[1.125rem] shrink-0"
    >
      <path d={paths[name] ?? "M5 6h14 M5 12h14 M5 18h10"} />
    </svg>
  );
}

export function EyeMark() {
  return (
    <svg aria-hidden="true" viewBox="0 0 32 32" fill="none" className="size-6">
      <path d="M3 16s5-9 13-9 13 9 13 9-5 9-13 9S3 16 3 16Z" stroke="currentColor" strokeWidth="2.5" />
      <circle cx="16" cy="16" r="4.5" fill="currentColor" />
    </svg>
  );
}
