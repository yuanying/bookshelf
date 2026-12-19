import { expect, test, type Page } from "@playwright/test";

const voyage = "/?read=" + encodeURIComponent("kindle:asin:B0FIXTURE1");

// The book pages live in a frame inside a closed shadow root, which locators cannot reach.
async function bookFrame(page: Page) {
  await expect(page.getByRole("slider", { name: "読んでいる位置" })).toBeEnabled();
  const find = () => page.frames().find(frame => frame.url().startsWith("blob:"));
  await expect.poll(() => find() !== undefined).toBe(true);
  return find()!;
}

async function position(page: Page) {
  return Number(await page.getByRole("slider", { name: "読んでいる位置" }).inputValue());
}

async function turn(page: Page, pages: number) {
  for (let i = 0; i < pages; i++) {
    const before = await position(page);
    await page.keyboard.press("ArrowLeft");
    await expect.poll(() => position(page)).toBeGreaterThan(before);
  }
}

test("EPUB は縦書きで開き、右綴じの本として ← で先へ進む", async ({ page }) => {
  await page.goto(voyage);
  const frame = await bookFrame(page);
  expect(await frame.evaluate(() => getComputedStyle(document.body).writingMode)).toBe("vertical-rl");
  await turn(page, 2);
  const ahead = await position(page);
  await page.keyboard.press("ArrowRight");
  await expect.poll(() => position(page)).toBeLessThan(ahead);
});

test("読んでいた位置を覚えていて、本の詳細から続きを読める", async ({ page }) => {
  await page.goto(voyage);
  await bookFrame(page);
  await turn(page, 4);
  const left = await position(page);
  await page.getByRole("button", { name: "戻る" }).click();
  await page.getByRole("link", { name: /続きから読む/ }).click();
  await bookFrame(page);
  expect(await position(page)).toBe(left);
});

test("名前を付けたしおりが本の詳細に並び、そこから挟んだ頁へ戻れる", async ({ page }) => {
  await page.goto(voyage);
  await bookFrame(page);
  await turn(page, 3);
  const marked = await position(page);
  await page.getByRole("button", { name: "この頁にしおりを挟む" }).click();
  await page.getByRole("button", { name: "しおり", exact: true }).click();
  await page.getByLabel("しおりの名前").fill("霧笛の手前");
  await page.getByLabel("しおりのメモ").fill("ここの会話を覚えておく");
  await page.keyboard.press("Escape");
  await turn(page, 3);
  await page.getByRole("button", { name: "戻る" }).click();
  await expect(page.getByText("ここの会話を覚えておく")).toBeVisible();
  await page.getByRole("link", { name: /霧笛の手前/ }).click();
  await bookFrame(page);
  expect(await position(page)).toBe(marked);
});

test("横書きに切り替えた組み方は、開き直しても保たれる", async ({ page }) => {
  await page.goto(voyage);
  await bookFrame(page);
  await page.getByRole("button", { name: "設定" }).click();
  await page.getByRole("button", { name: "横書き" }).click();
  // The view replaces its frame when the direction changes, so a read may land on the frame being removed.
  const horizontal = async () => (await bookFrame(page)).evaluate(() => getComputedStyle(document.body).writingMode)
    .catch(() => "replaced");
  await expect.poll(horizontal).toBe("horizontal-tb");
  await page.reload();
  await expect.poll(horizontal).toBe("horizontal-tb");
});

test("本に入っているスクリプトは読む画面で動かない", async ({ page }) => {
  await page.goto(voyage);
  await bookFrame(page);
  await turn(page, 1);
  const scripted = async () => (await bookFrame(page)).evaluate(() => document.querySelector("script") !== null)
    .catch(() => false);
  await expect.poll(scripted).toBe(true);
  expect(await page.evaluate(() => document.documentElement.dataset.bookScript)).toBeUndefined();
});

test("ゆっくりの話を読みながらその話の感想を書き、一覧の次の話へ進める", async ({ page }) => {
  await page.goto("/?collection=yukkuri&sort=rating");
  await page.getByRole("link", { name: /封を切らない手紙/ }).click();
  await bookFrame(page);
  await page.getByRole("textbox", { name: "自分の感想" }).fill("封を切らないままなのがいい。");
  await page.getByRole("button", { name: "保存" }).click();
  await expect(page.getByText("封を切らないままなのがいい。", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "次の話", exact: true }).click();
  await expect(page.getByRole("banner").getByText("名前のない舟")).toBeVisible();
  await expect(page.getByRole("textbox", { name: "自分の感想" })).toBeEmpty();
});

test("一度開いた本は、開き直すときに取り寄せ直さない", async ({ page }) => {
  const sent: number[] = [];
  page.on("response", response => {
    if (response.url().includes("/download?format=epub")) sent.push(response.status());
  });
  await page.goto(voyage);
  await bookFrame(page);
  await page.reload();
  await bookFrame(page);
  expect(sent).toEqual([200, 304]);
});

test.describe("電話", () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });

  // The paginator's own snap after a touch used to race with the turn and freeze the book.
  // A phone hides the bar with the slider while reading, so this reads the percentage on the page.
  test("左端のタップで、章の境目を越えて読み進められる", async ({ page }) => {
    await page.goto(voyage);
    await bookFrame(page);
    const percent = async () => parseInt(await page.getByText(/^\d+%$/).locator("visible=true").innerText());
    for (let i = 0; i < 3; i++) {
      const before = await percent();
      await page.touchscreen.tap(40, 420);
      await expect.poll(percent).toBeGreaterThan(before);
    }
  });
});
