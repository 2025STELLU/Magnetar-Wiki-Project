import styled from 'styled-components'
import { Button } from './Console.styles'

export const Permissions = styled.section`
  margin: 14px 0 20px;
  border-radius: 12px;
  border: 1px solid var(--line);
  background: white;
  overflow-wrap: anywhere;
  fieldset {
    margin: 0;
    padding: 0;
    min-width: 0;
    border: none;
  }
  p {
    margin: 0;
    color: var(--muted);
    font-size: 13px;
  }
  button,
  select {
    cursor: pointer;
  }
  button:disabled,
  select:disabled {
    cursor: not-allowed;
  }
  #acl-editor {
    border-top: 1px solid var(--line);
    padding: clamp(10px, 1.5vw, 18px);
    display: grid;
    gap: 12px;
  }
  #acl-editor[hidden] {
    display: none;
  }
  #acl-protected {
    border-left: 3px solid #b3740f;
    background: #fff7e7;
    color: #774a0d;
    padding: 8px 10px;
    border-radius: 6px;
  }
  @media (max-width: 640px) {
    && :is(button, select, input) {
      min-height: 44px;
    }
  }
`

export const Toggle = styled.button`
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  text-align: left;
  padding: 11px 14px;
  background: #f4f7ff;
  border: 0;
  border-radius: 11px;
  color: var(--ink);
  &[aria-expanded='true'] {
    border-radius: 11px 11px 0 0;
  }
  :is(i, small) {
    color: var(--accent);
  }
  i:last-child {
    margin-left: auto;
    transition: transform 180ms;
  }
  &[aria-expanded='true'] i:last-child {
    transform: rotate(180deg);
  }
  &:hover {
    background: #e9efff;
  }
`

export const Row = styled.div`
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  select,
  input {
    flex: 1 1 12rem;
  }
  label {
    font-weight: 600;
  }
`

export const Choice = styled.button`
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 11px;
  min-height: 36px;
  max-width: 100%;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: white;
  color: var(--muted);
  transition:
    background-color 140ms,
    border-color 140ms;
  &:hover,
  &[aria-pressed='true'] {
    background: #ecf1ff;
    color: #294eb4;
    border-color: #92a8e6;
  }
  &[aria-pressed='true'] {
    font-weight: 650;
  }
`

export const Rules = styled.div`
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 295px), 1fr));
  gap: 0 22px;
  label {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(104px, 37%);
    align-items: center;
    gap: 8px;
    min-width: 0;
    border-bottom: 1px solid #e7edf6;
    padding: 6px 0;
  }
  && select[data-state='allow'] {
    background-color: #edfbf3;
    color: #166342;
    border-color: #84c8a7;
  }
  && select[data-state='deny'] {
    background-color: #fff1f1;
    color: #993142;
    border-color: #e7acb2;
  }
  select:disabled {
    opacity: 0.78;
  }
`

export const Actions = styled(Row)`
  padding-top: 2px;
  ${Button} {
    margin-left: auto;
  }
`

export const Preview = styled.section`
  min-width: 0;
  padding: 12px;
  border-radius: 10px;
  background: var(--wash);
  && select {
    min-width: 0;
    width: 0;
    flex: 1 1 105px;
  }
  && :is(button, select):focus-visible {
    outline: 2px solid var(--ink);
    outline-offset: 2px;
  }
  && p {
    margin-top: 6px;
  }
  dl {
    margin: 10px 0 0;
    display: grid;
    gap: 6px;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 192px), 1fr));
  }
  dl > div {
    padding: 8px 11px;
    background: white;
    border-radius: 7px;
  }
  dt {
    float: left;
    font-weight: 600;
    margin-right: 8px;
  }
  dd {
    margin: 0;
    text-align: right;
    font-size: 13px;
  }
  dd b {
    display: inline-block;
    background: #fceef0;
    color: #903344;
    border-radius: 5px;
    padding: 0 6px;
  }
  dd b[data-allowed='true'] {
    background: #e6f7ef;
    color: #196243;
  }
  dd span {
    display: block;
    clear: both;
    padding-top: 4px;
    text-align: left;
    color: var(--muted);
  }
`
