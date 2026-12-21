// Shared line icons follow the same grid at every desktop scale.
const icons = {
  book:'M12 6Q7 3 2 4v15q5-1 10 2 5-3 10-2V4q-5-1-10 2v15',
  pen:'m15 5 4 4M4 20l4-1L21 6l-4-4L4 15z',
  file:'M14 2H5v20h14V7zM14 2v6h5M9 12h6m-6 4h5',
  folder:'M2 7V4h7l3 3h10v13H2zM2 10h20',
  plus:'M12 4v16M4 12h16', x:'m6 6 12 12M6 18 18 6',
  side:'M3 4h18v16H3zM9 4v16',
  import:'M4 14v6h16v-6M12 3v12m-5-5 5 5 5-5',
  export:'M4 14v6h16v-6M12 15V3M7 8l5-5 5 5',
  globe:'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M2 12h20M12 2q-8 10 0 20 8-10 0-20',
  search:'M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0m-2 5 6 6',
  language:'M2 5h12M8 2v3M4 9q2 5 8 7M12 5q-2 8-10 12M12 21l5-13 5 13m-8-4h6',
  moon:'M20 15A9 9 0 0 1 9 3 9 9 0 1 0 20 15Z',
  sun:'M17 12a5 5 0 1 1-10 0 5 5 0 1 1 10 0M12 1v2m0 18v2M1 12h2m18 0h2M4 4l2 2m12 12 2 2M4 20l2-2M18 6l2-2',
  drop:'M3 4h4m4 0h4m4 0h2v2M3 8v4m0 4v4h3m4 0h2M13 10l4 12 2-5 5-2Z',
  refresh:'M20 4v6h-6M4 20v-6h6M20 10a8 8 0 0 0-15-2m-1 6a8 8 0 0 0 15 2',
  save:'M4 3h12l5 5v13H4zM8 3v6h8V3M8 21v-8h9v8',
  copy:'M9 8h12v13H9zM5 16H3V3h12v2',
  undo:'M4 11h11a6 6 0 0 1 6 6v2M4 11l6-6m-6 6 6 6',
  redo:'M20 11H9a6 6 0 0 0-6 6v2M20 11l-6-6m6 6-6 6',
  code:'m7 7-5 5 5 5m10-10 5 5-5 5M14 4l-4 16',
  link:'m10 14 4-4M9 7l3-3a5.7 5.7 0 0 1 8 8l-3 3m-2 2-3 3a5.7 5.7 0 0 1-8-8l3-3',
  list:'M9 6h12M9 12h12M9 18h12M3 6h1m-1 6h1m-1 6h1',
  ordered:'M10 6h11M10 12h11M10 18h11M3 5l2-1v5M3 15q1-2 3 0l-3 4h3',
  quote:'M4 6h6v6l-4 6H4l2-6H4zM14 6h6v6l-4 6h-2l2-6h-2z',
};
function icon(name) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  const line = document.createElementNS(svg.namespaceURI, 'path');
  line.setAttribute('d', icons[name]);
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('aria-hidden', 'true');
  svg.classList.add('icon');
  svg.append(line);
  return svg;
}
