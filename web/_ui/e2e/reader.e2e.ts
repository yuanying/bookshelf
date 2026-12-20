import { expect, test, type Page } from "@playwright/test";

test.beforeEach(async ({ context }, info) => {
  await context.setExtraHTTPHeaders({ "X-Test-Writer": info.testId });
});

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

test("タブに戻ると別端末で挟んだしおりと最後の位置が詳細に現れる", async ({ page, browser }, info) => {
  const other = await browser.newPage({ extraHTTPHeaders: { "X-Test-Writer": info.testId } });
  try {
    await other.goto("/?item=kindle:asin:B0FIXTURE1");
    await expect(other.getByRole("link", { name: "読む", exact: true })).toBeVisible();
    await page.goto(voyage);
    await bookFrame(page);
    await turn(page, 3);
    const percent = await page.locator(".reader-percent").innerText();
    const saved = page.waitForResponse(r => r.url().endsWith("/api/library/changes") &&
      r.ok() && r.request().postDataJSON().some((change: { kind: string }) => change.kind === "bookmark"));
    await page.getByRole("button", { name: "この頁にしおりを挟む" }).click();
    await saved;
    await other.bringToFront();
    await other.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
    await expect(other.getByRole("button", { name: "外す" })).toBeVisible();
    await expect(other.getByRole("link", { name: `続きから読む（${percent}）` })).toBeVisible();
  } finally {
    await other.close();
  }
});

test("旧版の読書記録が初回にサーバーへ移って別端末でも読める", async ({ page, browser }, info) => {
  await page.addInitScript(() => {
    const book = { id: "kindle:asin:B0FIXTURE1", title: "航海", authors: [], collection: "kindle" };
    localStorage.setItem("bookshelf.reading." + book.id, JSON.stringify({
      book, bookmarks: [], status: "reading", last: { cfi: "epubcfi(/6/2)", fraction: 0.42, label: "港" },
    }));
  });
  const saved = page.waitForResponse(r => r.url().endsWith("/api/library/changes") && r.ok());
  await page.goto("/");
  await saved;
  const other = await browser.newPage({ extraHTTPHeaders: { "X-Test-Writer": info.testId } });
  try {
    await other.goto("/?item=kindle:asin:B0FIXTURE1");
    await expect(other.getByRole("link", { name: "続きから読む（42%）" })).toBeVisible();
  } finally {
    await other.close();
  }
});

test("引用は保存済みの自分の感想の末尾に足す", async ({ page }) => {
  await page.request.put("/api/items/kindle:asin:B0FIXTURE1/review", { data: { body: "以前の感想。" } });
  await page.goto(voyage);
  const frame = await bookFrame(page);
  await frame.evaluate(() => document.getSelection()!.selectAllChildren(document.querySelector("h1")!));
  await page.getByRole("button", { name: "引用して感想へ" }).click();
  await expect(page.getByLabel("自分の感想")).toHaveValue(/^以前の感想。\n\n> 灯台守/);
});

test("版違いで章が見つからないときは進み具合から再開する", async ({ page }) => {
  await page.goto(voyage);
  await bookFrame(page);
  await turn(page, 5);
  const left = await position(page);
  await page.goto(voyage + "&at=epubcfi(/6/9998!/4/2:0)");
  await bookFrame(page);
  expect(Math.abs(await position(page) - left)).toBeLessThan(25);
});

for (const [id, title] of [["kindle:asin:B0FIXTURE1", "測候所の冬"], ["narou:カクヨム:123", "返事"]]) {
  test(`詳細の目次から「${title}」の本文を開く`, async ({ page }) => {
    await page.goto("/?item=" + encodeURIComponent(id));
    await page.locator("summary").filter({ hasText: "目次" }).click();
    await page.getByRole("link", { name: new RegExp(title) }).click();
    const frame = await bookFrame(page);
    await expect(frame.locator("body")).toContainText(title);
    await expect(page).toHaveURL("/?read=" + encodeURIComponent(id));
  });
}

test("目次を章名で絞り込んで後半の話を開く", async ({ page }) => {
  await page.goto("/?read=narou:カクヨム:123");
  await bookFrame(page);
  await page.getByRole("button", { name: "目次" }).click();
  await page.getByRole("searchbox", { name: "章を探す" }).fill("返事");
  await expect(page.getByRole("button", { name: /白い門/ })).toHaveCount(0);
  await page.getByRole("button", { name: /第11話.*返事/ }).click();
  await expect.poll(() => position(page)).toBeGreaterThan(700);
});

test("別タブの変更通知が届かなくても他の本の読書記録を消さない", async ({ page, context }) => {
  await page.addInitScript(() => addEventListener("storage", e => e.stopImmediatePropagation()));
  await page.goto(voyage);
  await bookFrame(page);
  const other = await context.newPage();
  await other.goto("/?read=narou:カクヨム:123");
  await bookFrame(other);
  await other.close();
  await turn(page, 1);
  await page.goto("/");
  await expect(page.getByRole("region", { name: "続きから読む" }).getByRole("link", { name: /月の庭/ })).toBeVisible();
});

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

test("右綴じの本で左へスクロールすると次のページに進む", async ({ page }) => {
  await page.goto(voyage);
  await bookFrame(page);
  const before = await position(page);
  const { width, height } = page.viewportSize()!;
  await page.mouse.move(width / 2, height / 2);
  await page.mouse.wheel(-200, 0);
  await expect.poll(() => position(page)).toBeGreaterThan(before);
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

test("本文の索引にある anko 番号だけをたどり、戻ると元の話を読める", async ({ page }) => {
  await page.goto("/?read=yukkuri:4100");
  const frame = await bookFrame(page);
  const session = await page.context().newCDPSession(page);
  await expect.poll(async () => {
    const { nodes } = await session.send("Accessibility.getFullAXTree");
    return nodes.filter(n => n.role?.value === "link" && n.name?.value.startsWith("anko")).map(n => n.name?.value);
  }).toEqual(["anko4107"]);

  const point = await frame.evaluate(() => {
    const node = Array.from(document.querySelector("body > div")!.childNodes).find(n => n.nodeValue?.includes("anko4107"))!;
    const range = document.createRange();
    const start = node.nodeValue!.indexOf("anko4107");
    range.setStart(node, start);
    range.setEnd(node, start + "anko4107".length);
    const rect = range.getClientRects()[0];
    const box = window.frameElement!.getBoundingClientRect();
    return { x: box.left + rect.left + rect.width / 2, y: box.top + rect.top + rect.height / 2 };
  });
  await page.mouse.click(point.x, point.y);
  await expect(page.getByRole("banner")).toContainText("潮だまりの地図");
  await page.getByRole("button", { name: "戻る" }).click();
  await expect(page.getByRole("banner")).toContainText("朝焼けの丘");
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
    if (response.url().includes("/files/items/") && response.url().endsWith(".epub")) sent.push(response.status());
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
