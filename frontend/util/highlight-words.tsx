import React from 'react'

export function highlightWords(text: string, words: Array<string>): React.ReactNode {
  const ranges: Array<{ start: number; end: number }> = []
  const { searchText, offsets } = lowercaseWithOffsets(text)
  const searchWords = words.map(x => x.toLowerCase()).filter((x, i, a) => !!x && a.indexOf(x) === i)
  searchWords.forEach(word => {
    const allPositions = findAll(searchText, word)
    allPositions.forEach(pos => {
      const start = offsets ? offsets.get(pos) : pos
      const end = offsets ? offsets.get(pos + word.length) : pos + word.length
      // Case folding can expand a character (for example, İ becomes i + dot).
      // Only highlight matches that cover whole original characters.
      if (start !== undefined && end !== undefined) ranges.push({ start, end })
    })
  })
  if (!ranges.length) {
    return text
  }
  ranges.sort((a, b) => a.start - b.start)
  let mergedCount = 0
  for (const range of ranges) {
    const previous = ranges[mergedCount - 1]
    if (previous && range.start < previous.end) {
      previous.end = Math.max(previous.end, range.end)
    } else {
      ranges[mergedCount++] = range
    }
  }
  ranges.length = mergedCount
  const results: Array<React.ReactNode> = []
  for (let i = 0; i <= ranges.length; i++) {
    if (i === ranges.length) {
      results.push(<React.Fragment key={i}>{text.substring(ranges[ranges.length - 1].end)}</React.Fragment>)
      break
    }
    results.push(<React.Fragment key={`pre-${i}`}>{text.substring(i ? ranges[i - 1].end : 0, ranges[i].start)}</React.Fragment>)
    results.push(
      <span className="highlight" key={i}>
        {text.substring(ranges[i].start, ranges[i].end)}
      </span>,
    )
  }
  return results
}

function lowercaseWithOffsets(text: string): { searchText: string; offsets?: Map<number, number> } {
  const searchText = text.toLowerCase()
  if (searchText.length === text.length) return { searchText }

  // Preserve whole-string case-folding behavior (including contextual Greek
  // sigma) while mapping the expanded lowercase indices back to source offsets.
  const offsets = new Map<number, number>()
  let loweredOffset = 0
  for (let sourceOffset = 0; sourceOffset < text.length;) {
    const character = String.fromCodePoint(text.codePointAt(sourceOffset)!)
    const loweredLength = character.toLowerCase().length
    offsets.set(loweredOffset, sourceOffset)
    loweredOffset += loweredLength
    offsets.set(loweredOffset, sourceOffset + character.length)
    sourceOffset += character.length
  }
  return { searchText, offsets }
}

function findAll(text: string, word: string): Array<number> {
  // returns all positions of the specified word "p" in the string "s".
  // to-do: detect if words are part of other words, and don't treat them as separate.
  let i = text.indexOf(word)
  const positions: Array<number> = []
  while (i !== -1) {
    positions.push(i)
    i = text.indexOf(word, i + 1)
  }
  return positions
}
