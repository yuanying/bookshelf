// The EPUBs on the shelf carry no series metadata, so a series is inferred from
// the titles of one author: a shared beginning followed by a volume or a
// subtitle, or a shared trailing series name.

export type Titled = { id: string; collection: string; title: string; authors: string[] | null; date: string | null };
type Match = { name: string; edge: "start" | "end"; text: string };
export type Series<T> = Match & { key: string; author: string; volumes: T[] };

const edition = /^(完全版|新装版|決定版|特装版|合本版|電子版|文庫版|愛蔵版)$/;

/** Drops the publisher label and edition notes that Kindle appends to a title. */
export function plainTitle(title: string, collection?: string) {
  if (collection === "works") return title;
  let plain = title.normalize("NFKC").replace(/【[^】]*】/g, " ");
  for (let last = ""; last !== plain;) {
    last = plain;
    plain = plain.replace(/\s*\([^()]*\)\s*$/, "");
  }
  return plain.replace(/\s+/g, " ").trim();
}

const romans: Record<string, number> = { I: 1, V: 5, X: 10, L: 50 };
const kanji = "〇一二三四五六七八九十";

function volumeNumber(rest: string): number | null {
  const text = rest.trim().replace(/^第/, "").replace(/[巻部章話冊]$/, "").replace(/^[#\-.(]+|[)]+$/g, "");
  if (text === "") return 1;
  if (/^\d+$/.test(text)) return Number(text);
  if (/^[IVXL]+$/.test(text)) {
    let total = 0;
    for (let i = 0; i < text.length; i++) {
      const value = romans[text[i]], next = romans[text[i + 1]] ?? 0;
      total += value < next ? -value : value;
    }
    return total;
  }
  if (text === "上") return 1;
  if (text === "中") return 2;
  if (text === "下") return 3;
  if ([...text].every(char => kanji.includes(char))) {
    const tens = text.indexOf("十");
    if (tens < 0) return text.length === 1 ? kanji.indexOf(text) : null;
    return (tens === 0 ? 1 : kanji.indexOf(text[0])) * 10 + (text.length > tens + 1 ? kanji.indexOf(text[tens + 1]) : 0);
  }
  return null;
}

function sharedStart(a: string, b: string): Match | null {
  let length = 0;
  while (length < a.length && length < b.length && a[length] === b[length]) length++;
  const start = a.slice(0, length).trimEnd();
  const follows = (title: string) => {
    const rest = title.slice(start.length);
    return rest === "" || rest.startsWith(" ") || volumeNumber(rest) !== null;
  };
  return [...start].length >= 4 && follows(a) && follows(b) ? { name: start, edge: "start", text: start } : null;
}

function sharedEnd(a: string, b: string): Match | null {
  const left = a.split(" "), right = b.split(" ");
  const shared: string[] = [];
  while (shared.length < Math.min(left.length, right.length) - 1 &&
    left[left.length - 1 - shared.length] === right[right.length - 1 - shared.length]) {
    shared.unshift(left[left.length - 1 - shared.length]);
  }
  const name = shared.filter(word => !edition.test(word)).join(" ");
  return [...name].length >= 4 ? { name, edge: "end", text: shared.join(" ") } : null;
}

export function detectSeries<T extends Titled>(items: T[]): Series<T>[] {
  const groups = new Map<string, T[]>();
  for (const item of items) {
    const author = item.authors?.[0];
    if (!author) continue;
    const key = item.collection + "\n" + author;
    groups.set(key, [...groups.get(key) ?? [], item]);
  }
  const found: Series<T>[] = [];
  for (const group of groups.values()) {
    const titles = group.map(item => plainTitle(item.title));
    const matches = new Map<number, Match>();
    const root = group.map((_, index) => index);
    const find = (index: number): number => root[index] === index ? index : root[index] = find(root[index]);
    for (let i = 0; i < group.length; i++) {
      for (let j = i + 1; j < group.length; j++) {
        const match = sharedStart(titles[i], titles[j]) ?? sharedEnd(titles[i], titles[j]);
        if (!match) continue;
        const a = find(i), b = find(j);
        const known = [matches.get(a), matches.get(b), match].filter(n => n !== undefined);
        root[b] = a;
        matches.set(a, known.reduce((short, n) => n.name.length < short.name.length ? n : short));
      }
    }
    for (const [index, match] of matches) {
      const { name } = match;
      if (find(index) !== index) continue;
      const members = group.map((item, i) => ({ item, title: titles[i] })).filter((_, i) => find(i) === index);
      const numbers = members.map(member => member.title.startsWith(name) ? volumeNumber(member.title.slice(name.length)) : null);
      const numbered = numbers.every(n => n !== null) && new Set(numbers).size === numbers.length;
      const order = members.map((member, i) => ({ ...member, number: numbers[i] ?? 0 })).sort((a, b) =>
        numbered ? a.number - b.number
          : (a.item.date ?? "").localeCompare(b.item.date ?? "") || a.title.localeCompare(b.title, "ja"));
      const first = order[0].item;
      found.push({
        key: first.collection + ":" + first.authors![0] + ":" + name,
        ...match,
        author: first.authors![0],
        volumes: order.map(member => member.item),
      });
    }
  }
  return found.sort((a, b) => a.name.localeCompare(b.name, "ja"));
}

/** What distinguishes a volume inside its series: "III", "勇者の章", or the whole title. */
export function volumeLabel(seriesName: string, title: string) {
  const plain = plainTitle(title);
  if (plain.startsWith(seriesName)) {
    const rest = plain.slice(seriesName.length).trim();
    return rest === "" ? "1" : rest;
  }
  return plain.split(" ").filter(word => !seriesName.split(" ").includes(word) && !edition.test(word)).join(" ") || plain;
}
