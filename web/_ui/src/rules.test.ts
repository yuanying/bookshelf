import { expect, test } from "vitest";
import { groupBooks, seriesRule, type Rule } from "./rules";

function book(title: string, author = "汐見+航", collection = "kindle") {
  return { id: collection + title + author, title, authors: [author], collection, date: null };
}

const rule: Rule = { id: "1", name: "航海", title: "^航海記[12]$", author: "^汐見", collection: "both" };

test("題を整えてから第一著者との両方で絞り、両方の収集でも短編を含めない", () => {
  const first = book("航海記１ (架空文庫)");
  const second = book("航海記2", "汐見", "narou");
  const books = [first, second, book("航海記3"), book("航海記1", "汐見", "yukkuri"),
    { ...book("航海記1", "別人"), authors: ["別人", "汐見"] }];
  expect(groupBooks(books, [rule]).groups[0].volumes).toEqual([first, second]);
});

test("複数の規則に入った巻を除いて残りの巻だけで自動シリーズを作る", () => {
  const books = [book("海辺の街1"), book("海辺の街2"), book("海辺の街3")];
  const first = { ...rule, title: "1$", author: "" };
  const { groups, series } = groupBooks(books, [first, { ...first, id: "2" }]);
  expect(groups.map(group => group.volumes)).toEqual([[books[0]], [books[0]]]);
  expect(series[0].volumes).toEqual(books.slice(1));
});

test("規則にした先頭一致のシリーズは似た別の題や著者を拾わず、新刊を拾う", () => {
  const volumes = [book("海辺の街?1"), book("海辺の街?2")];
  const books = [...volumes, book("海辺の街?別伝"), book("海辺の街?1", "汐見+航子"), book("海辺の街?1", "汐見+航", "narou")];
  const generated = seriesRule(groupBooks(books, []).series[0], books);
  const next = book("海辺の街?3");
  expect(groupBooks([...books, next], [{ ...generated, id: "1" }]).groups[0].volumes).toEqual([...volumes, next]);
});

test("末尾一致で推定したシリーズには同じ末尾の新刊も入る", () => {
  const volumes = [book("雨 温室三部作"), book("風 温室三部作")];
  const generated = seriesRule(groupBooks(volumes, []).series[0], volumes);
  const books = [...volumes, book("雲 温室三部作")];
  expect(groupBooks(books, [{ ...generated, id: "1" }]).groups[0].volumes).toEqual(books);
});

test("先頭と末尾の一致が連鎖したシリーズも規則への変換で巻が抜けない", () => {
  const books = [book("遠い海の町 春"), book("遠い海の町 温室三部作"), book("雨 温室三部作")];
  const generated = seriesRule(groupBooks(books, []).series[0], books);
  expect(groupBooks(books, [{ ...generated, id: "1" }]).groups[0].volumes).toEqual(books);
});
