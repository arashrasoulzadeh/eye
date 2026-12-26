/** The retention endpoint returns ratios between zero and one. */
export function formatRetention(ratio: number, language: string) {
  return new Intl.NumberFormat(language, {
    style: "percent",
    minimumFractionDigits: 1,
    maximumFractionDigits: 1,
  }).format(ratio);
}
