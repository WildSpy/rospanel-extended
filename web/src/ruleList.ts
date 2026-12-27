// Splitting a pasted list of routing rules into entries.
//
// People bring their rules from an Xray or 3X-UI config, so a paste is as likely to be
// JSON — quoted, comma-separated, every backslash doubled — as one entry per line. Xray
// accepts such text as an entry without a word, and it then matches nothing.

// A chat app turns "full:www.example.com" into "full:[www.example.com](https://…)".
const LINK = /\[([^\]]+)\]\(https?:\/\/[^)]*\)/g

function clean(entry: string): string {
  const e = entry.trim()
  if (e.startsWith('regexp:')) {
    // No host name holds a backslash, so a doubled one is JSON's escaping.
    return e.replace(/\\\\/g, '\\')
  }
  return e.replace(LINK, '$1')
}

// splitCommas splits on the commas between entries, not on those inside a regexp's
// brackets: "[a-z]{2,6}" is one piece.
function splitCommas(line: string): string[] {
  const out: string[] = []
  let depth = 0
  let from = 0
  for (let i = 0; i < line.length; i++) {
    const c = line[i]
    if (c === '\\') i++
    else if (c === '{' || c === '[' || c === '(') depth++
    else if (c === '}' || c === ']' || c === ')') depth = Math.max(0, depth - 1)
    else if (c === ',' && depth === 0) {
      out.push(line.slice(from, i))
      from = i + 1
    }
  }
  out.push(line.slice(from))
  return out
}

// parseRuleList returns the entries of a pasted or typed list, without repeats.
export function parseRuleList(text: string): string[] {
  const quoted = text.match(/"(?:[^"\\\r\n]|\\.)*"/g)
  const entries = quoted
    ? quoted.map((q) => {
        try {
          return JSON.parse(q) as string
        } catch {
          // "\." is not a JSON escape: the text was unescaped already.
          return q.slice(1, -1)
        }
      })
    : text
        .split(/[\r\n]+/)
        .filter((line) => !/^\s*(#|\/\/)/.test(line))
        .flatMap(splitCommas)
  return [...new Set(entries.map(clean).filter(Boolean))]
}
