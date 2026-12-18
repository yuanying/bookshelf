import { readFile } from "node:fs/promises";
import { expect, test } from "@playwright/test";

test("検索結果を縦一列のリストと横に並ぶアイコンに切り替えられる", async ({ page }) => {
  await page.goto("/");
  const books = page.getByRole("listitem");
  const top = (index: number) => books.nth(index).evaluate(el => el.getBoundingClientRect().top);
  await page.getByRole("button", { name: "リスト" }).click();
  expect(await top(1)).toBeGreaterThan(await top(0));
  await page.getByRole("button", { name: "アイコン" }).click();
  expect(await top(1)).toBe(await top(0));
});

test("途中で表示件数を変えると絞り込みを保って先頭から指定件数を取得する", async ({ page }) => {
  await page.goto("/?collection=yukkuri&cursor=2");
  await expect(page.getByRole("listitem")).toHaveCount(4);
  const pending = page.waitForResponse("**/api/search?*");
  await page.getByLabel("表示件数").selectOption("50");
  expect(new URL((await pending).url()).searchParams.get("limit")).toBe("50");
  await expect(page.getByRole("listitem")).toHaveCount(6);
  await expect(page).toHaveURL("/?collection=yukkuri");
});

test("本棚を開き直すと表示形式と表示件数が復元される", async ({ page }) => {
  await page.goto("/");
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
  await page.goto("/");
  await page.getByRole("link", { name: /月の庭/ }).click();
  const pending = page.waitForEvent("download");
  await page.getByRole("link", { name: "EPUB", exact: true }).click();
  const download = await pending;
  expect(await readFile(await download.path(), "utf8")).toBe("epub fixture");
});

test("yukkuri の絞り込みと並びを順位指定の EPUB に引き継ぐ", async ({ page }, testInfo) => {
  await page.goto("/");
  await page.getByRole("link", { name: "yukkuri", exact: true }).click();
  await page.getByLabel("著者").fill("青井");
  await page.getByLabel("開始日").fill("2024-01-01");
  await page.getByLabel("終了日").fill("2024-12-31");
  await page.getByLabel("最低評価").fill("5");
  await page.getByLabel("並び順").selectOption("rating");
  await page.getByRole("button", { name: "検索", exact: true }).click();
  await expect(page.getByLabel("並び順")).toHaveValue("rating");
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
