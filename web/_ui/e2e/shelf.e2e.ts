import { readFile } from "node:fs/promises";
import { expect, test } from "@playwright/test";

test("検索結果を縦一列のリストと横に並ぶ表紙に切り替えられる", async ({ page }) => {
  await page.goto("/?collection=kindle");
  const books = page.getByRole("listitem");
  const top = (index: number) => books.nth(index).evaluate(el => el.getBoundingClientRect().top);
  await page.getByRole("button", { name: "リスト" }).click();
  expect(await top(1)).toBeGreaterThan(await top(0));
  await page.getByRole("button", { name: "表紙" }).click();
  expect(await top(1)).toBe(await top(0));
});

test("続きを読み込んだあとで表示件数を変えると絞り込みを保って先頭から指定件数を取得する", async ({ page }) => {
  await page.goto("/?collection=yukkuri");
  await expect(page.getByRole("listitem")).toHaveCount(20);
  await page.getByRole("button", { name: "さらに表示" }).click();
  await expect(page.getByRole("listitem")).toHaveCount(36);
  const pending = page.waitForResponse("**/api/search?*");
  await page.getByLabel("表示件数").selectOption("50");
  const query = new URL((await pending).url()).searchParams;
  expect([query.get("limit"), query.get("cursor"), query.get("collection")]).toEqual(["50", null, "yukkuri"]);
  await expect(page.getByRole("listitem")).toHaveCount(36);
});

test("本棚を開き直すと表示形式と表示件数が復元される", async ({ page }) => {
  await page.goto("/?collection=kindle");
  await page.getByRole("button", { name: "リスト" }).click();
  await page.getByLabel("表示件数").selectOption("100");
  await page.reload();
  await expect(page.getByRole("button", { name: "リスト", pressed: true })).toBeVisible();
  await expect(page.getByLabel("表示件数")).toHaveValue("100");
});

test("検索結果から本を開き、他の人の感想を残して自分の感想を編集・削除できる", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("searchbox").fill("月の庭");
  await page.getByRole("button", { name: "検索", exact: true }).click();
  await page.getByRole("link", { name: /月の庭/ }).click();
  await expect(page.getByRole("heading", { name: "月の庭" })).toBeVisible();

  const editor = page.getByRole("textbox", { name: "自分の感想" });
  await editor.fill("庭に行ってみたい。");
  await page.getByRole("button", { name: "保存" }).click();
  await expect(page.getByText("庭に行ってみたい。", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "編集" }).click();
  await editor.fill("月が満ちる夜に、あの庭を歩いてみたい。");
  await page.getByRole("button", { name: "保存" }).click();
  await expect(page.getByText(/月が満ちる夜に/)).toBeVisible();
  await page.reload();
  await expect(page.getByText(/月が満ちる夜に/)).toBeVisible();
  page.once("dialog", dialog => dialog.accept());
  await page.getByRole("button", { name: "削除" }).click();
  await expect(editor).toBeEmpty();
  await page.reload();
  await expect(editor).toBeEmpty();
  await expect(page.getByText("最後の手紙が好き。")).toBeVisible();
});

test("詳細で選んだ形式の原本をダウンロードできる", async ({ page }) => {
  await page.goto("/?item=" + encodeURIComponent("narou:カクヨム:123"));
  const pending = page.waitForEvent("download");
  await page.getByRole("link", { name: "MOBI", exact: true }).click();
  const download = await pending;
  expect(await readFile(await download.path(), "utf8")).toBe("mobi fixture");
});

test("yukkuri の絞り込みと並びを順位指定の EPUB に引き継ぐ", async ({ page }, testInfo) => {
  await page.goto("/");
  await page.getByRole("link", { name: "ゆっくり", exact: true }).click();
  await page.getByText("絞り込み").click();
  await page.getByLabel("著者").fill("青井");
  await page.getByLabel("開始日").fill("2024-01-01");
  await page.getByLabel("終了日").fill("2024-12-31");
  await page.getByLabel("最低評価").fill("5");
  await page.getByLabel("並び順").selectOption("rating");
  await page.getByRole("button", { name: "検索", exact: true }).click();
  await expect(page.getByLabel("並び順")).toHaveValue("rating");
  await page.getByText("この並びを 1 冊の EPUB にまとめる").click();
  await page.getByLabel("順位の範囲").check();
  await page.getByLabel("開始順位").fill("2");
  await page.getByLabel("終了順位").fill("3");
  const pending = page.waitForEvent("download");
  await page.getByRole("link", { name: "EPUB にまとめる" }).click();
  const download = await pending;
  await download.saveAs(testInfo.outputPath("bundle.epub"));
  const url = new URL(download.url());
  expect(Object.fromEntries(url.searchParams)).toEqual({
    collection: "yukkuri", author: "青井", date_from: "2024-01-01", date_to: "2024-12-31",
    min_rating: "5", sort: "rating", rank_from: "2", rank_to: "3",
  });
});

test("同じ著者の続き物は 1 つのシリーズにまとまり、巻の順に並ぶ", async ({ page }) => {
  await page.goto("/?view=collections");
  await page.getByRole("link", { name: /灯台守の航海日誌/ }).click();
  await expect(page.getByRole("heading", { name: "灯台守の航海日誌 北洋測候所記録" })).toBeVisible();
  await expect(page.getByRole("listitem").getByRole("strong")).toHaveText([
    "灯台守の航海日誌 北洋測候所記録", "灯台守の航海日誌 北洋測候所記録II", "灯台守の航海日誌 北洋測候所記録III",
  ]);
});

test("自動シリーズを規則にして対象を絞り、削除すると元のシリーズに戻る", async ({ page }) => {
  await page.goto("/?view=collections");
  const series = page.getByRole("link", { name: /灯台守の航海日誌/ });
  await series.click();
  await page.getByRole("button", { name: "規則にする" }).click();
  await expect(page.getByRole("listitem")).toHaveCount(3);
  await expect(page.getByLabel("対象の収集")).toHaveValue("kindle");
  const title = page.getByLabel("題の正規表現");
  await title.fill("[");
  await page.getByRole("button", { name: "規則を保存" }).click();
  await expect(page.getByRole("alert")).toContainText("題");
  await title.fill("III$");
  await page.getByLabel("規則の名前").fill("最後の巻");
  await page.getByRole("button", { name: "規則を保存" }).click();
  await page.goto("/?view=collections");
  await expect(series).toContainText("2 冊");
  await page.getByRole("link", { name: /最後の巻/ }).click();
  await expect(page.getByRole("listitem").getByRole("strong")).toHaveText(["灯台守の航海日誌 北洋測候所記録III"]);
  page.once("dialog", dialog => dialog.accept());
  await page.getByRole("button", { name: "規則を削除" }).click();
  await expect(series).toContainText("3 冊");
});

test("自分で作ったコレクションに入れた本が、コレクションの画面に並ぶ", async ({ page }) => {
  await page.goto("/?item=" + encodeURIComponent("kindle:asin:B0FIXTURE8"));
  await page.getByText("コレクションに追加").click();
  await page.getByLabel("新しいコレクションの名前").fill("冬に読み返す");
  await page.getByRole("button", { name: "作る" }).click();
  await page.goto("/?view=collections");
  await page.getByRole("link", { name: /冬に読み返す/ }).click();
  await expect(page.getByRole("link", { name: /ここは夜明けの停車場/ })).toBeVisible();
});

test("EPUB から取り出した表紙が、表紙の一覧・リスト・本の詳細に出る", async ({ page }) => {
  const shown = () => page.locator("img").first().evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth > 0);
  await page.goto("/?collection=kindle");
  await expect.poll(shown).toBe(true);
  await page.getByRole("button", { name: "リスト" }).click();
  await expect.poll(shown).toBe(true);
  await page.goto("/?item=" + encodeURIComponent("kindle:asin:B0FIXTURE6"));
  await expect.poll(shown).toBe(true);
});
