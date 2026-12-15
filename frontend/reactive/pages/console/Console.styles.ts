import { createElement, TableHTMLAttributes } from 'react'
import { Link } from 'react-router-dom'
import styled, { css, keyframes } from 'styled-components'
import { t } from '~util/i18n'

const appear = keyframes`
  from { opacity: 0; transform: translateY(5px); }
  to { opacity: 1; transform: translateY(0); }
`
const pulse = keyframes`
  50% { opacity: .45; }
`

export const Shell = styled.div`
  --ink: #192740;
  --muted: #53647e;
  --accent: #3758c6;
  --line: #d9e0ed;
  --wash: #f4f6fa;
  display: grid;
  grid-template-columns: 238px minmax(0, 1fr);
  align-items: start;
  min-height: 100vh;
  min-height: 100dvh;
  background: var(--wash);
  color: var(--ink);
  font:
    14px/1.6 system-ui,
    'Microsoft YaHei',
    sans-serif;
  text-align: left;
  color-scheme: light;

  @media (prefers-color-scheme: dark) {
    &:has(#subsite-console) {
      background: #0d1424;
    }
  }

  &,
  & *,
  & *::before,
  & *::after {
    box-sizing: border-box;
  }
  & :is(button, input, textarea, select) {
    font: inherit;
    max-width: 100%;
  }
  & :is(button, a) {
    touch-action: manipulation;
  }
  & :is(button, a, input, select, textarea, [tabindex]):focus-visible {
    outline: 3px solid #345acb;
    outline-offset: 2px;
  }
  @media (max-width: 820px) {
    grid-template-columns: minmax(0, 1fr);
    align-content: start;
  }
  @media (prefers-reduced-motion: reduce) {
    &,
    & *,
    & *::before,
    & *::after {
      animation: none !important;
      transition: none !important;
      scroll-behavior: auto !important;
    }
  }
`

export const Skip = styled.a`
  position: fixed;
  top: 8px;
  left: 8px;
  z-index: 5;
  padding: 8px 16px;
  border-radius: 8px;
  background: white;
  color: var(--accent);
  transform: translateY(-160%);
  &:focus {
    transform: none;
  }
`

export const Sidebar = styled.nav`
  position: sticky;
  top: 0;
  height: 100vh;
  height: 100dvh;
  overflow: auto;
  overscroll-behavior: contain;
  scrollbar-width: thin;
  scrollbar-color: #506384 transparent;
  padding: 20px 14px;
  color: #e4edff;
  background: linear-gradient(155deg, #1f3156, #13213d 54%);
  && :is(a, button):focus-visible {
    outline-color: #b6ddff;
  }
  a,
  a:visited {
    color: inherit;
    text-decoration: none;
  }
  button {
    display: inline-flex;
    gap: 8px;
    align-items: center;
    justify-content: center;
    border: 0;
    background: transparent;
    color: inherit;
    cursor: pointer;
  }
  @media (min-width: 821px) and (max-height: 980px) {
    padding-block: 12px;
    a[data-console-route] {
      padding-block: 5px;
    }
    a[href='/']:last-child {
      margin-top: 8px;
    }
  }
  @media (max-width: 820px) {
    position: static;
    height: auto;
    padding: 12px 16px;
    overscroll-behavior: auto;
  }
`

export const Brand = styled.div`
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 0 6px;
  && > a {
    display: flex;
    min-width: 0;
    gap: 10px;
    align-items: center;
    margin-inline: -6px;
    padding-inline: 6px;
    border-radius: 9px;
    font-weight: 650;
    font-size: 16px;
    color: #e4edff;
    background: transparent;
    text-decoration: none;
    transition: background-color 150ms ease;
    &:hover,
    &:focus-visible {
      background: #293f68;
    }
    &:focus-visible {
      outline: 3px solid #a4cdff;
      outline-offset: 2px;
    }
    &:active {
      background: #20365d;
    }
  }
  a img { flex: none; }
  span {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  small {
    display: block;
    font-size: 12px;
    font-weight: 500;
    color: #cedffa;
  }
  && button {
    display: none;
    flex-shrink: 0;
    min-height: 40px;
    border: 1px solid #53688d;
    border-radius: 8px;
    padding: 0 10px;
    @media (max-width: 820px) {
      display: inline-flex;
    }
  }
`

export const Sections = styled.div<{ $expanded: boolean }>`
  @media (max-width: 820px) {
    display: grid;
    grid-template-rows: ${p => (p.$expanded ? '1fr' : '0fr')};
    opacity: ${p => (p.$expanded ? 1 : 0)};
    visibility: ${p => (p.$expanded ? 'visible' : 'hidden')};
    transition:
      grid-template-rows 230ms cubic-bezier(.22, .8, .24, 1),
      opacity 160ms ease,
      visibility 0s ${p => (p.$expanded ? '0ms' : '230ms')};
    pointer-events: ${p => (p.$expanded ? 'auto' : 'none')};
    > div {
      min-height: 0;
      overflow: hidden;
      margin-inline: -6px;
      padding-inline: 6px;
    }
    a:last-child {
      margin-bottom: 6px;
    }
  }
`

export const Find = styled.div`
  display: flex;
  align-items: center;
  gap: 9px;
  background: #101e38;
  border: 1px solid #435980;
  border-radius: 9px;
  margin: 18px 0 10px;
  padding-left: 12px;
  color: #c7d5ee;
  transition: border-color 160ms, box-shadow 160ms;
  > i {
    transition: transform 180ms ease, color 180ms;
  }
  &:focus-within > i {
    transform: scale(1.12);
    color: #a5d6ff;
  }
  &:focus-within {
    border-color: #94bbff;
    box-shadow: 0 0 0 2px #364f81;
  }
  && input {
    flex: 1;
    min-width: 0;
    height: 38px;
    border: 0;
    background: transparent;
    color: #fff;
    padding: 0;
    outline: none;
    font-size: 14px;
  }
  input::placeholder {
    color: #bdcce6;
  }
  button {
    width: 36px;
    height: 36px;
  }
`

export const Group = styled.div`
  padding: 15px 12px 6px;
  @media (min-width: 821px) and (max-height: 980px) {
    padding-block: 9px 3px;
  }
  color: #a9bedf;
  font-size: 12px;
  letter-spacing: 0.07em;
`

const navLink = css`
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 8px 12px;
  margin: 2px 0;
  border-radius: 8px;
  position: relative;
  transition:
    background-color 160ms ease,
    color 160ms ease,
    transform 180ms cubic-bezier(.22, .8, .24, 1);
  &::before {
    content: '';
    position: absolute;
    inset: 18% auto 18% 0;
    width: 3px;
    border-radius: 3px;
    background: #a7e4ff;
    transform: scaleY(0);
    opacity: 0;
    transition: transform 220ms cubic-bezier(.2, .9, .25, 1.25), opacity 140ms;
  }
  i {
    width: 17px;
    text-align: center;
    color: #a7c0ea;
    transition: transform 180ms ease, color 160ms;
  }
  &:is(:hover, :focus-visible) {
    background-color: #2d4063;
    i {
      color: #d6ecff;
      transform: scale(1.12);
    }
  }
  @media (hover: hover) and (pointer: fine) {
    &:hover {
      transform: translateX(3px);
    }
  }
  &:active {
    transform: scale(.98);
  }
  &[aria-current='page'] {
    background-color: #3457bd;
    background-image: linear-gradient(105deg, #3987eb55, transparent 80%);
    font-weight: 650;
    &::before {
      opacity: 1;
      transform: scaleY(1);
    }
    i {
      color: white;
    }
  }
  @media (max-width: 820px) {
    padding-block: 11px;
  }
`
export const NavItem = styled(Link)`
  ${navLink}
`
export const Back = styled.a`
  ${navLink}
  margin-top: 18px;
  border: 1px solid #405578;
`

export const Main = styled.main`
  width: 100%;
  min-width: 0;
  max-width: 1400px;
  margin: 0 auto;
  padding: clamp(10px, 2.25vw, 36px);
  &&:focus {
    outline: none;
  }
`

export const Panel = styled.div`
  padding: clamp(14px, 2.1vw, 32px);
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 18px;
  box-shadow: 0 2px 5px #24365d04, 0 12px 38px #24365d08;
  overflow-wrap: anywhere;
  animation: ${appear} 210ms ease-out;
  @media (prefers-color-scheme: dark) {
    &:has(#subsite-console) {
      background: #151f34;
      border-color: #384964;
    }
  }
  :is(select, textarea, input:not([type='checkbox'], [type='radio'], [type='color'])) {
    min-width: 0;
    min-height: 40px;
    padding: 8px 11px;
    color: var(--ink);
    border: 1px solid #b4c1d6;
    border-radius: 8px;
    background: #fff;
    transition: border-color 160ms;
  }
  :is(select, textarea, input, button, a) {
    scroll-margin-block: 12px 84px;
  }
  :is(select, textarea, input):focus {
    border-color: var(--accent);
  }
  :is(select, textarea, input):disabled {
    background: var(--wash);
    color: var(--muted);
  }
  :is(input, select) {
    accent-color: var(--accent);
  }
  textarea {
    resize: vertical;
  }
  input[type='color'] {
    cursor: pointer;
  }
  @media (max-width: 640px) {
    div[style*='display: flex'] {
      flex-wrap: wrap;
    }
    :is(input, select, textarea) {
      font-size: 16px;
    }
  }
`

export const Split = styled.div`
  display: grid;
  grid-template-columns: minmax(220px, 30%) minmax(0, 1fr);
  align-items: start;
  gap: 24px;
  @media (max-width: 1000px) {
    grid-template-columns: minmax(0, 1fr);
  }
`
export const H1 = styled.h1`
  font-size: clamp(22px, 2.4vw, 29px);
  font-weight: 700;
  line-height: 1.4;
  margin: 0 0 8px;
  padding: 0;
  border: 0;
  color: var(--ink);
`
export const Desc = styled.p`
  font-size: 14px;
  color: var(--muted);
  margin: 0 0 24px;
`
export const CardGrid = styled.div`
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 164px), 1fr));
  gap: 14px;
  &:has([data-console-stat]) {
    gap: clamp(8px, 1vw, 14px);
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 21%), 1fr));
    @media (max-width: 1050px) {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  @media (max-width: 520px) {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
  }
`
export const Card = styled.div`
  border: 1px solid var(--line);
  border-radius: 14px;
  padding: clamp(12px, 1.4vw, 20px);
  background: #fff;
`
export const CardValue = styled.div`
  font-size: clamp(22px, 2.6vw, 34px);
  font-weight: 680;
  color: var(--ink);
  font-variant-numeric: tabular-nums;
`
export const CardLabel = styled.div`
  font-size: 14px;
  color: var(--muted);
  margin-top: 4px;
`
export const Stat = styled(Link)<{ $pending?: boolean }>`
  --metric: ${p => (p.$pending ? '#89520e' : 'var(--accent)')};
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto;
  align-items: center;
  gap: 6px 10px;
  padding: clamp(12px, 1.1vw, 18px);
  border-radius: 12px;
  border: 1px solid ${p => (p.$pending ? '#ead3a5' : '#d9e4fc')};
  background: ${p => (p.$pending ? '#fffaed' : '#f4f7ff')};
  i {
    color: var(--metric);
  }
  i:last-of-type {
    grid-area: 1 / 3;
    font-size: 12px;
    transition: transform 160ms ease;
  }
  ${CardLabel} {
    grid-area: 1 / 2;
    color: ${p => (p.$pending ? 'var(--metric)' : 'var(--muted)')};
    margin: 0;
    font-weight: 550;
  }
  ${CardValue} {
    grid-column: 1 / -1;
    line-height: 1.2;
    letter-spacing: -.02em;
  }
  @media (max-width: 520px) {
    padding: 10px;
    gap: 6px;
    i:last-of-type { display: none; }
    ${CardLabel} { grid-column: 2 / -1; font-size: 13px; }
  }
  &,
  &:hover,
  &:visited {
    text-decoration: none;
  }
  transition:
    border-color 160ms ease,
    box-shadow 160ms ease;
  &:is(:hover, :focus-visible) {
    border-color: var(--metric);
    box-shadow: 0 4px 12px #142d5c0d;
  }
  @media (prefers-reduced-motion: no-preference) {
    &:is(:hover, :focus-visible) i:last-of-type { transform: translateX(3px); }
  }
`
export const Shortcut = styled(Link)`
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 16px;
  border: 1px solid var(--line);
  border-radius: 12px;
  transition:
    border-color 160ms,
    background 160ms;
  &,
  &:hover,
  &:visited {
    text-decoration: none;
    color: var(--ink);
  }
  &:hover {
    border-color: #94a9ec;
    background: #f6f8ff;
  }
  i {
    color: var(--accent);
    font-size: 18px;
  }
  small {
    display: block;
    color: var(--muted);
    font-size: 13px;
  }
`
export const Links = styled.div`
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  @media (max-width: 600px) {
    grid-template-columns: minmax(0, 1fr);
  }
  gap: 12px;
`
export const Bar = styled.div`
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 18px;
  color: var(--muted);
`

export const Field = styled.div`
  margin-bottom: 18px;
  max-width: 520px;
  min-width: 0;
`
export const Label = styled.label`
  display: block;
  font-size: 14px;
  font-weight: 600;
  color: var(--ink);
  margin-bottom: 6px;
`
export const Input = styled.input`
  width: 100%;
`

export const DetailHeader = styled.header`
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 4px 12px;
  margin: 16px 0 4px;
  h2 {
    min-width: 0;
    margin: 0;
    scroll-margin-block-start: 12px;
    font-size: 18px;
  }
  button {
    min-height: 44px;
    padding: 6px 10px;
    border: 0;
    border-radius: 7px;
    background: transparent;
    color: var(--accent);
    cursor: pointer;
  }
  button:hover:not(:disabled) {
    background: var(--wash);
  }
  button:disabled {
    color: var(--muted);
    cursor: not-allowed;
  }
`

export const PermissionLeave = styled.dialog`
  width: min(440px, calc(100% - 28px));
  inset: 0;
  margin: auto;
  padding: 20px clamp(14px, 4vw, 24px);
  border: 1px solid var(--line);
  border-radius: 16px;
  background: white;
  color: var(--ink);
  box-shadow: 0 16px 60px #101e3852;
  animation: ${appear} 160ms ease-out;
  &::backdrop {
    background: #101e387a;
  }
  h2 {
    margin: 0;
    font-size: 18px;
  }
  p {
    margin: 8px 0 16px;
    color: var(--muted);
  }
  footer {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: 8px;
  }
  button {
    min-height: 44px;
  }
  button[data-discard] {
    border: 1px solid #deb8bc;
    background: #fff2f3;
    color: #882833;
  }
`
const Scroll = styled.div`
  overflow-x: auto;
  overscroll-behavior-inline: contain;
  scrollbar-color: #889dbc var(--wash);
  max-width: 100%;
  margin: 0 0 18px;
  border: 1px solid var(--line);
  border-radius: 11px;
`
const Data = styled.table`
  border-collapse: collapse;
  font-variant-numeric: tabular-nums;
  width: 100%;
  margin: 0;
  color: var(--ink);
  th,
  td {
    min-width: 68px;
    text-align: left;
    padding: 9px 12px;
    font-size: 14px;
    border: 0;
    border-bottom: 1px solid #e6ebf5;
    vertical-align: middle;
    overflow-wrap: anywhere;
  }
  th {
    background: #edf2fc;
    color: #334968;
    font-weight: 600;
    white-space: nowrap;
    font-size: 13px;
  }
  @media (max-width: 640px) {
    th, td {
      padding: 8px;
      min-width: 52px;
    }
    td:first-child:has(button) { min-width: 124px; }
    td:last-child { min-width: 104px; }
  }
  tbody tr:last-child td {
    border-bottom: 0;
  }
  tbody tr {
    transition: background 120ms;
  }
  tbody tr:nth-child(even) { background: #f9fbfe; }
  tbody tr:is(:hover, :focus-within) {
    background: #eef4ff;
    box-shadow: inset 3px 0 var(--accent);
  }
  td input[type='number'] {
    width: 120px;
    font-variant-numeric: tabular-nums;
  }
`

export function Table(props: TableHTMLAttributes<HTMLTableElement>) {
  return createElement(Scroll, { tabIndex: 0, role: 'region', 'aria-label': t('console.shell.tables') }, createElement(Data, props))
}

export const RowButton = styled.button`
  border: 0;
  padding: 4px;
  background: none;
  color: var(--accent);
  text-align: left;
  cursor: pointer;
  overflow-wrap: anywhere;
  &:is(:hover, :focus-visible) {
    text-decoration: underline;
  }
`

export const Button = styled.button`
  display: inline-flex;
  justify-content: center;
  align-items: center;
  gap: 8px;
  min-height: 40px;
  padding: 8px 16px;
  font-size: 14px;
  font-weight: 600;
  color: white;
  background: var(--accent);
  border: 0;
  border-radius: 9px;
  cursor: pointer;
  transition:
    filter 150ms ease,
    transform 150ms ease;
  &:hover:not(:disabled) {
    filter: brightness(0.91);
  }
  &:active:not(:disabled) {
    transform: translateY(1px);
  }
  &:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }
`
type NoticeProps = { $kind?: 'error' | 'ok' }
export const Notice = styled.div.attrs<NoticeProps>(p => ({ role: p.$kind === 'ok' ? 'status' : 'alert' }))<NoticeProps>`
  margin: 0 0 16px;
  padding: 12px 14px;
  font-size: 14px;
  border-radius: 9px;
  color: ${p => (p.$kind === 'ok' ? '#116245' : '#94212e')};
  background: ${p => (p.$kind === 'ok' ? '#eaf9f1' : '#fff0f1')};
  border: 1px solid ${p => (p.$kind === 'ok' ? '#9fdbbf' : '#f1c0c4')};
  border-inline-start: 4px solid currentColor;
  animation: ${appear} 160ms ease-out;
`
export const Loading = styled.div.attrs({ role: 'status' })`
  color: var(--muted);
  padding: 24px 0;
  &::before {
    content: '';
    display: inline-block;
    width: 9px;
    height: 9px;
    border-radius: 50%;
    margin-right: 9px;
    background: var(--accent);
    animation: ${pulse} 1s ease-in-out infinite;
  }
`

const trace = keyframes`
  from { stroke-dashoffset: 1; }
  to { stroke-dashoffset: 0; }
`

export const Overview = styled.header`
  position: relative;
  isolation: isolate;
  overflow: hidden;
  padding: clamp(18px, 2.25vw, 30px);
  padding-right: min(39%, 400px);
  border-radius: 15px;
  margin-bottom: 14px;
  background: radial-gradient(ellipse at 80% 12%, #385cb9, transparent 60%), linear-gradient(115deg, #102341, #203f87);
  &::before {
    content: '';
    position: absolute;
    z-index: -2;
    inset: 0;
    background:
      linear-gradient(90deg, #a4dfff17 1px, transparent 1px),
      linear-gradient(#a4dfff17 1px, transparent 1px);
    background-size: 28px 28px;
    mask-image: linear-gradient(90deg, transparent 30%, black);
    pointer-events: none;
  }
  ${H1} {
    color: #fff;
    letter-spacing: 0.035em;
  }
  ${Desc} {
    color: #daeaff;
    margin: 0;
    line-height: 1.6;
  }
  svg {
    position: absolute;
    z-index: -1;
    top: 50%;
    right: 0;
    width: min(50%, 480px);
    transform: translateY(-50%);
    pointer-events: none;
  }
  @media (prefers-reduced-motion: no-preference) {
    [data-field] {
      stroke-dasharray: 1;
      animation: ${trace} 950ms ease-out both;
    }
  }
  @media (max-width: 540px) {
    padding-right: 31%;
    svg {
      width: 58%;
      right: -11%;
    }
  }
`

export const SettingsFields = styled.fieldset`
  padding: 0;
  margin: 0;
  min-width: 0;
  border: 0;
`

export const SettingsSection = styled.fieldset`
  display: grid;
  min-width: 0;
  gap: 16px;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  padding: 16px;
  border: 1px solid var(--line);
  border-radius: 12px;
  margin: 0 0 24px;
  legend {
    padding: 0 8px;
    font-size: 17px;
    font-weight: 650;
    color: var(--ink);
  }
  ${Field} {
    max-width: none;
    margin: 0;
  }
  ${Field}:last-child:nth-of-type(odd) {
    grid-column: 1 / -1;
  }
  @media (max-width: 640px) {
    grid-template-columns: minmax(0, 1fr);
    padding: 12px;
  }
`

export const ActionBar = styled.div`
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  position: sticky;
  bottom: 0;
  background: white;
  border-top: 1px solid var(--line);
  padding: 14px 0;
  color: var(--muted);
  ${Button} {
    margin-left: auto;
  }
  ${Notice} {
    margin: 0;
    max-width: 100%;
  }
  @media (max-height: 520px), (max-width: 480px) {
    position: static;
  }
`
