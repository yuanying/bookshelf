import * as v from "valibot";
import { detectSeries, plainTitle, type Series, type Titled } from "./series";

function pattern(field: string) {
  return v.pipe(v.string(), v.check(value => {
    try {
      new RegExp(value, "u");
      return true;
    } catch {
      return false;
    }
  }, field + "の正規表現が正しくありません。"));
}

export const ruleFields = v.object({
  name: v.pipe(v.string(), v.trim(), v.nonEmpty("規則の名前を入力してください。")),
  title: pattern("題"),
  author: pattern("第一著者"),
  collection: v.picklist(["kindle", "narou", "both"]),
});
export const rule = v.object({ id: v.string(), ...ruleFields.entries });
export type Rule = v.InferOutput<typeof rule>;

export function groupBooks<T extends Titled>(all: T[], rules: Rule[]) {
  const matched = new Set<string>();
  const groups = rules.map(rule => {
    const title = new RegExp(rule.title, "u");
    const author = new RegExp(rule.author, "u");
    const volumes = all.filter(book =>
      (book.collection === "kindle" || book.collection === "narou") &&
      (rule.collection === "both" || rule.collection === book.collection) &&
      author.test(book.authors?.[0] ?? "") && title.test(plainTitle(book.title)));
    for (const book of volumes) matched.add(book.id);
    return { rule, volumes };
  });
  const series = detectSeries(all.filter(book => !matched.has(book.id)));
  const seriesOf = new Map(series.flatMap(found => found.volumes.map(volume => [volume.id, found] as const)));
  return { all, groups, series, seriesOf };
}

const escape = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

export function seriesRule(series: Series<Titled>, all: Titled[]): Omit<Rule, "id"> {
  const collection = series.volumes[0].collection;
  if (collection !== "kindle" && collection !== "narou") throw new Error("対象外の収集です。");
  let title = series.edge === "start" ? "^" + escape(series.text) : escape(series.text) + "$";

  const base = new RegExp(title, "u");
  const members = new Set(series.volumes.map(book => plainTitle(book.title)));
  const missing = [...members].filter(name => !base.test(name));
  const extra = all.filter(book => book.collection === collection && book.authors?.[0] === series.author)
    .map(book => plainTitle(book.title)).filter(name => base.test(name) && !members.has(name));
  if (extra.length) {
    const rest = series.edge === "start" ? escape(series.text) : ".*" + title;
    title = "^(?!(?:" + extra.map(escape).join("|") + ")$)" + rest;
  }
  if (missing.length) title += "|^(?:" + missing.map(escape).join("|") + ")$";
  return { name: series.name, collection, title, author: "^" + escape(series.author) + "$" };
}
