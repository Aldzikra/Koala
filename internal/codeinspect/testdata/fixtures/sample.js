export function process(items) {
  let total = 0;
  for (const item of items) {
    if (!item) continue;
    if (item.ok) {
      total += item.value;
    } else {
      total -= 1;
    }
  }
  return total;
}
