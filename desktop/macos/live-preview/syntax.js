import { Autolink, GFM, Strikethrough } from "@lezer/markdown";

const dollarMath = {
  defineNodes: ["MarkdownMath"],
  parseInline: [{
    name: "MarkdownMath",
    parse(context, next, from) {
      if (next !== 36) return -1;
      const input = context.slice(from, Math.min(context.end, from + 4096));
      const match = input.startsWith("$$")
        ? /^\$\$((?:\\[\s\S]|[^$\\]|\$(?!\$))+?)\$\$/.exec(input)
        : /^\$(?![\s$])((?:\\[^\n]|[^$\\\n])+?)\$(?![\d$])/.exec(input);
      if (!match || !match[1].trim() || (input[1] !== "$" && /\s$/.test(match[1]))) return -1;
      return context.addElement(context.elt("MarkdownMath", from, from + match[0].length));
    },
  }],
};

const wikiLinks = {
  defineNodes: ["WikiLink"],
  parseInline: [{
    name: "WikiLink",
    before: "Link",
    parse(context, next, from) {
      if (next !== 91 || context.char(from + 1) !== 91) return -1;
      const text = context.slice(from, Math.min(context.end, from + 2048));
      const match = /^\[\[([^\r\n\[\]]+)\]\]/.exec(text);
      return match ? context.addElement(context.elt("WikiLink", from, from + match[0].length)) : -1;
    },
  }],
};

export const markdownExtensions = [GFM, dollarMath, wikiLinks];

// A table cell holds a single line of prose: "- " or "#" is just text there.
export const cellExtensions = [Strikethrough, Autolink, dollarMath, wikiLinks, {
  remove: ["LinkReference", "IndentedCode", "FencedCode", "Blockquote", "HorizontalRule", "BulletList", "OrderedList",
    "ATXHeading", "HTMLBlock", "SetextHeading"],
}];
