import styled from 'styled-components'
import { Button, Desc, Input, Label, SettingsSection } from './Console.styles'

export const Section = styled(SettingsSection)`
  grid-template-columns: minmax(0, 1fr);
  align-items: start;
  gap: 12px;
  ${Desc} {
    margin: 0;
  }
`

export const Pair = styled.div`
  display: grid;
  gap: 12px 18px;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 17rem), 1fr));
  align-items: start;
`

export const IconLabel = styled(Label)`
  display: flex;
  gap: 8px;
  align-items: center;
  img {
    object-fit: contain;
  }
`

export const Controls = styled.div`
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 8px;
  ${Button} {
    width: auto;
    margin: 0;
    min-height: 36px;
    padding: 5px 12px;
  }
  @media (pointer: coarse) {
    ${Button}, input[type=file] {
      min-height: 44px;
    }
  }
`

export const Picker = styled(Input)`
  &&[type='file'] {
    flex: 1 1 11rem;
    width: 0;
    min-width: min(100%, 10rem);
    min-height: 36px;
    padding: 3px 6px 3px 3px;
    font-size: 13px;
    text-overflow: ellipsis;
  }
  &::file-selector-button {
    color: var(--ink);
    background: var(--wash);
    border: 0;
    border-radius: 5px;
    padding: 5px 9px;
    margin-inline-end: 8px;
    cursor: pointer;
    font: inherit;
    font-weight: 600;
  }
  &:not(:disabled)::file-selector-button:hover {
    background: var(--line);
  }
  @media (pointer: coarse) {
    &&[type='file'] {
      min-height: 44px;
    }
    &::file-selector-button {
      min-height: 36px;
    }
  }
`
