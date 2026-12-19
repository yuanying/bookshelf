const paths = {
  back: <path d="M12.5 4 6.5 10l6 6" />,
  toc: <path d="M4 5.5h12M4 10h12M4 14.5h8" />,
  marks: <><path d="M5.5 3.5h7v13l-3.5-2.6-3.5 2.6z" /><path d="M14.5 5.5v9" /></>,
  search: <><circle cx="9" cy="9" r="5" /><path d="m13 13 3.5 3.5" /></>,
  review: <path d="M4 16l.8-3.4L13.6 3.8a1.5 1.5 0 0 1 2.1 0l.5.5a1.5 1.5 0 0 1 0 2.1L7.4 15.2z" />,
  settings: <><path d="M3 15.5 6.7 5h.6L11 15.5M4.4 12h5.2" /><path d="M12.5 15.5 15 9h.4l2.4 6.5M13.3 13.5h3.6" /></>,
  ribbon: <path d="M6 3.5h8V17l-4-3.2L6 17z" />,
  close: <path d="m5 5 10 10M15 5 5 15" />,
};

export function Icon({ name }: { name: keyof typeof paths }) {
  return (
    <svg className="icon" viewBox="0 0 20 20" width="20" height="20" fill="none" stroke="currentColor"
      stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
      {paths[name]}
    </svg>
  );
}
