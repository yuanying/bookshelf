import { expect, test } from "vitest";
import { detectSeries } from "./series";

function book(title: string, author = "汐見 航", date = "2024-01-01") {
  return { id: title, collection: "kindle", title, authors: [author], date };
}
const titles = (items: { title: string }[]) => items.map(item => item.title);

test("ローマ数字の巻は 1 つのシリーズになり、数字のない巻を 1 巻として巻数順に並ぶ", () => {
  const series = detectSeries([
    book("灯台守の航海日誌　北洋測候所記録IX (架空の新文芸)"),
    book("灯台守の航海日誌　北洋測候所記録II (架空の新文芸)"),
    book("灯台守の航海日誌　北洋測候所記録 (架空の新文芸)"),
    book("灯台守の航海日誌　北洋測候所記録IV (架空の新文芸)"),
  ]);
  expect(series).toHaveLength(1);
  expect(series[0].name).toBe("灯台守の航海日誌 北洋測候所記録");
  expect(titles(series[0].volumes).map(title => title.match(/記録(\w*)/)?.[1])).toEqual(["", "II", "IV", "IX"]);
});

test("副題で分かれる巻は版の注記を無視してまとまり、刊行日順に並ぶ", () => {
  const series = detectSeries([
    book("月を拾ったのは誰か　潮騒の章【電子特別版】 (架空文庫)", "犬飼 朔", "2025-05-30"),
    book("月を拾ったのは誰か【電子特別版】 (架空文庫)", "犬飼 朔", "2023-09-29"),
    book("月を拾ったのは誰か　預言の章　【電子特別版】 (架空文庫)", "犬飼 朔", "2024-08-01"),
  ]);
  expect(series).toHaveLength(1);
  expect(series[0].name).toBe("月を拾ったのは誰か");
  expect(series[0].volumes.map(volume => volume.date)).toEqual(["2023-09-29", "2024-08-01", "2025-05-30"]);
});

test("題の末尾に同じシリーズ名を持つ本がまとまる", () => {
  const series = detectSeries([
    book("硝子の植物園 完全版 温室三部作 (架空ワークス文庫)", "紅野 いと"),
    book("雨の標本箱 完全版 温室三部作 (架空ワークス文庫)", "紅野 いと"),
  ]);
  expect(series.map(found => found.name)).toEqual(["温室三部作"]);
});

test("著者が違う本と、語の途中まで同じだけの題はまとめない", () => {
  const series = detectSeries([
    book("灯台守の航海日誌", "汐見 航"),
    book("灯台守の航海日誌II", "別の 著者"),
    book("また世界の終わりですか?", "犬飼 朔"),
    book("また世界の果てで会いましょう", "犬飼 朔"),
    book("最後の魔法(架空文庫nex)", "犬飼 朔"),
  ]);
  expect(series).toEqual([]);
});
