import styled, { keyframes } from 'styled-components'
import { Button, H1, Input, Label, Notice } from './Console.styles'

const settle = keyframes`
  from { opacity: 0; transform: translateY(4px); }
  to { opacity: 1; transform: translateY(0); }
`

export const Surface = styled.div`
  --paper: #fff;
  --tint: #eef3ff;
  --teal: #067465;
  --danger: #a2303d;
  --control: #b4c1d6;
  --action: #3758c6;
  --action-ink: #fff;
  container-type: inline-size;
  overflow-wrap: anywhere;
  color: var(--ink);
  && :is(input, select) {
    width: 100%;
    background: var(--paper);
    border-color: var(--control);
    &:focus {
      border-color: var(--accent);
    }
    &[aria-invalid='true'] {
      border-color: var(--danger);
    }
    &:disabled {
      background: var(--wash);
    }
    &::placeholder {
      color: var(--muted);
    }
  }
  && button:not(:disabled),
  select:not(:disabled) {
    cursor: pointer;
  }
  && button:disabled {
    cursor: not-allowed;
  }
  && ${Button} {
    background: var(--action);
    color: var(--action-ink);
  }
  && :is(button, input, select, a):focus-visible {
    outline-color: var(--accent);
    outline-width: 2px;
  }
  a,
  a:visited {
    color: var(--accent);
  }
  @media (prefers-color-scheme: dark) {
    --paper: #151f34;
    --ink: #ecf2ff;
    --muted: #b2c3df;
    --accent: #a6c3ff;
    --action: #a6c3ff;
    --action-ink: #102043;
    --line: #384964;
    --tint: #21375b;
    --wash: #1b2942;
    --teal: #84e5ce;
    --danger: #ffacb2;
    --control: #627796;
    color-scheme: dark;
    background: var(--paper);
    && ${Notice}[role='alert'] {
      color: #ffc3c9;
      background: #482631;
      border-color: #bb7783;
    }
    && ${Notice}[role='status'] {
      color: #9decce;
      background: #113a37;
      border-color: #518679;
    }
  }
  @media (max-width: 640px) {
    && :is(button, input, select) {
      min-height: 44px;
    }
  }
`

export const Mast = styled.header`
  position: relative;
  isolation: isolate;
  overflow: hidden;
  padding: clamp(16px, 2.1vw, 26px);
  padding-inline-end: min(32%, 286px);
  border-radius: 14px;
  background: radial-gradient(ellipse at 87% 10%, #2e639f, transparent 52%), linear-gradient(115deg, #112544, #244790);
  color: #fff;
  margin-bottom: 16px;
  &::after {
    content: '';
    position: absolute;
    inset: 0;
    z-index: -2;
    background: radial-gradient(#9bdfff45 0.8px, transparent 1px) 0 0 / 14px 14px;
    mask-image: linear-gradient(90deg, transparent 25%, black);
  }
  span {
    color: #a9e7fc;
    font-size: 13px;
    font-weight: 600;
  }
  ${H1} {
    color: #fff;
    margin: 4px 0;
  }
  p {
    color: #dfedff;
    margin: 0;
  }
  svg {
    position: absolute;
    top: 50%;
    right: 2%;
    transform: translateY(-50%);
    width: min(29%, 246px);
    z-index: -1;
    pointer-events: none;
  }
  svg circle,
  svg path {
    animation: ${settle} 420ms ease-out both;
  }
  @container (max-width: 520px) {
    padding-inline-end: 16px;
    span {
      display: block;
      padding-inline-end: 25%;
    }
    p {
      font-size: 13px;
    }
    svg {
      top: 35px;
      width: min(30%, 112px);
      opacity: 0.76;
    }
  }
`

export const Layout = styled.div`
  display: grid;
  align-items: start;
  gap: 16px;
  grid-template-columns: minmax(0, 0.87fr) minmax(0, 1.13fr);
  @container (max-width: 720px) {
    grid-template-columns: minmax(0, 1fr);
  }
`

export const Section = styled.section`
  container-type: inline-size;
  padding: clamp(12px, 1.65vw, 22px);
  background: var(--paper);
  border-radius: 14px;
  border: 1px solid var(--line);
  min-width: 0;
  animation: ${settle} 220ms ease-out both;
  &:only-child {
    grid-column: 1 / -1;
  }
  &:last-child:not(:only-child) {
    animation-delay: 55ms;
  }
  h2,
  h3 {
    display: flex;
    gap: 9px;
    align-items: center;
    margin: 0;
    color: var(--ink);
    font-size: 15px;
    font-weight: 650;
  }
  h2 {
    margin-bottom: 16px;
    font-size: 18px;
  }
  h2 i {
    width: 32px;
    line-height: 32px;
    border-radius: 10px;
    text-align: center;
    background: var(--tint);
    color: var(--accent);
    font-size: 14px;
  }
  &:last-child:not(:only-child) h2 i {
    color: var(--teal);
    background: color-mix(in srgb, var(--teal) 11%, var(--paper));
  }
  p {
    margin: 6px 0 14px;
    color: var(--muted);
    font-size: 13px;
  }
  fieldset {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 14px;
    @container (min-width: 620px) {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 24px;
    }
  }
  fieldset p {
    margin-bottom: 0;
  }
  ${Input} + ${Label} {
    margin-top: 14px;
  }
  ${Label} {
    margin-bottom: 5px;
  }
  #subsite-create {
    width: 100%;
    @container (min-width: 620px) {
      display: flex;
      width: auto;
      min-width: 180px;
      margin-left: auto;
    }
  }
  #subsite-create i {
    transition: transform 150ms ease;
  }
  #subsite-create:hover:not(:disabled) i {
    transform: translateX(3px);
  }
`

export const Topline = styled.div`
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 4px;
  margin-bottom: 16px;
  h2 {
    margin-bottom: 0;
  }
  a {
    display: none;
  }
  @media (max-width: 1060px) {
    a {
      display: inline-flex;
      align-items: center;
      gap: 5px;
      font-size: 13px;
      min-height: 44px;
    }
  }
`

export const Target = styled.div`
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  flex-wrap: wrap;
  a {
    font-size: 13px;
  }
`

export const Hosts = styled.dl`
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  align-items: baseline;
  gap: 8px 14px;
  margin: 0;
  padding: 12px;
  background: var(--wash);
  border-radius: 10px;
  color: var(--muted);
  font-size: 13px;
  dt {
    display: flex;
    gap: 7px;
    align-items: center;
  }
  dt i {
    width: 15px;
    text-align: center;
    color: var(--accent);
  }
  dt:last-of-type i {
    color: var(--teal);
  }
  dd {
    margin: 0;
    color: var(--ink);
    font:
      13px/1.6 ui-monospace,
      Consolas,
      monospace;
  }
  @container (max-width: 275px) {
    grid-template-columns: minmax(0, 1fr);
    gap: 2px;
    dt:last-of-type {
      margin-top: 4px;
    }
  }
`

export const Status = styled.div`
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  margin: 6px 0 10px;
  color: var(--danger);
  &:is([data-state='hint'], [data-state='checking']) {
    color: var(--muted);
  }
  &[data-state='available'] {
    color: var(--teal);
  }
`

export const Note = styled.div`
  padding: 10px 12px;
  margin: 14px 0;
  border-radius: 9px;
  font-size: 13px;
  color: var(--ink);
  background: var(--tint);
  i {
    color: var(--accent);
    margin-right: 5px;
  }
`

export const Grant = styled.form`
  display: grid;
  align-items: end;
  grid-template-columns: 1fr 1fr auto;
  gap: 10px;
  margin-bottom: 8px;
  > div {
    min-width: 0;
  }
  @container (max-width: 455px) {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    button {
      grid-column: 1 / -1;
    }
  }
  @container (max-width: 340px) {
    grid-template-columns: minmax(0, 1fr);
  }
`

export const Help = styled.details`
  color: var(--muted);
  font-size: 13px;
  padding-bottom: 8px;
  margin-bottom: 14px;
  border-bottom: 1px solid var(--line);
  summary {
    color: var(--accent);
    cursor: pointer;
    padding: 6px 0;
  }
  summary:focus-visible {
    outline: 2px solid currentColor;
    outline-offset: 2px;
  }
`

export const Row = styled.div`
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  justify-content: space-between;
  margin-block: 8px;
`

export const Quiet = styled.button`
  padding: 5px 10px;
  min-height: 36px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--paper);
  color: var(--accent);
  transition:
    background 140ms,
    border-color 140ms;
  &:hover:not(:disabled) {
    background: var(--tint);
    border-color: currentColor;
  }
  &:disabled {
    opacity: 0.65;
  }
`

export const Search = styled.form`
  display: grid;
  gap: 8px;
  grid-template-columns: minmax(0, 1fr) auto;
`

export const Assignments = styled.ul`
  max-height: 23rem;
  overflow: auto;
  scrollbar-width: thin;
  list-style: none;
  margin: 10px 0 0;
  padding: 0;
  li {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1.25fr) auto;
    align-items: center;
    gap: 6px;
    padding: 10px 5px;
    border-bottom: 1px solid var(--line);
    &:last-child {
      border: 0;
      padding-bottom: 6px;
    }
    &:focus-within {
      background: var(--wash);
    }
  }
  bdi {
    font-weight: 600;
  }
  span {
    justify-self: start;
    padding: 3px 8px;
    border-radius: 7px;
    color: var(--teal);
    background: var(--wash);
    font-size: 13px;
    max-width: 100%;
  }
  span[data-role='admin'] {
    background: var(--tint);
    color: var(--accent);
  }
  button {
    color: var(--danger);
  }
  @container (max-width: 340px) {
    li {
      grid-template-columns: minmax(0, 1fr) auto;
    }
    span {
      grid-area: 2 / 1;
    }
    button {
      grid-area: 1 / 2 / span 2;
    }
  }
`
