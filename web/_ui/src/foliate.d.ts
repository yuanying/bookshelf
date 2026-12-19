declare module "foliate-js/view.js" {
  export type TOCItem = { label: string; href: string; subitems?: TOCItem[] | null };
  export type Book = {
    metadata?: { title?: string | Record<string, string>; language?: string };
    toc?: TOCItem[];
    dir?: string;
    sections: { linear?: string; size: number }[];
  };
  export type Location = {
    cfi: string;
    fraction: number;
    range: Range;
    tocItem?: TOCItem | null;
    section?: { current: number; total: number };
  };
  export type SearchExcerpt = { pre: string; match: string; post: string };
  export type SearchResult =
    | "done"
    | { progress: number }
    | { label: string; subitems: { cfi: string; excerpt: SearchExcerpt }[] };
  export interface Renderer extends HTMLElement {
    setStyles(css: string): void;
    next(distance?: number): Promise<void>;
    prev(distance?: number): Promise<void>;
    readonly pages: number;
    readonly scrolled: boolean;
    readonly atEnd: boolean;
    readonly atStart: boolean;
  }
  export class View extends HTMLElement {
    book: Book;
    renderer: Renderer;
    lastLocation: Location | null;
    open(book: Blob | Book): Promise<void>;
    close(): void;
    init(options: { lastLocation?: string | null; showTextStart?: boolean }): Promise<void>;
    goTo(target: string | number): Promise<{ index: number } | undefined>;
    getSectionFractions(): number[];
    goToFraction(fraction: number): Promise<void>;
    next(distance?: number): Promise<void>;
    prev(distance?: number): Promise<void>;
    search(options: { query: string }): AsyncGenerator<SearchResult>;
    clearSearch(): void;
    deselect(): void;
  }
}

declare module "foliate-js/epubcfi.js" {
  export function compare(a: string, b: string): number;
  export function collapse(cfi: string, toEnd?: boolean): string;
}
