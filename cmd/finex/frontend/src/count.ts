// count is "1 row" or "3 rows": n with the singular or plural noun.
export const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
