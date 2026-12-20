import * as React from 'react'
import { Link } from 'react-router-dom'
import styled from 'styled-components'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'
import { palettes } from './ThemePalettes'

const Grid = styled.div`
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(225px, 100%), 1fr));
  gap: 16px;
  margin-bottom: 28px;
`

const Tile = styled.article`
  min-width: 0;
  display: flex;
  flex-direction: column;
  border: 1px solid ${({ theme }) => theme.windowStrong};
  border-radius: 15px;
  padding: 12px;
  background: ${({ theme }) => theme.uiBackground};
  color: ${({ theme }) => theme.foreground};
  &[data-active='true'] {
    border-color: ${({ theme }) => theme.accent};
    box-shadow: inset 0 0 0 1px ${({ theme }) => theme.accent};
  }
  h3 {
    margin: 14px 3px 4px;
    font-size: 17px;
    color: inherit;
  }
  p {
    margin: 0 3px 16px;
    font-size: 13px;
    color: ${({ theme }) => theme.uiForeground};
    line-height: 1.65;
  }
  footer {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    margin-top: auto;
  }
  footer a {
    color: ${({ theme }) => theme.accent};
    font-size: 13px;
  }
  @media (prefers-reduced-motion: no-preference) {
    transition: border-color 160ms ease;
    &:hover,
    &:focus-within {
      border-color: ${({ theme }) => theme.accent};
    }
    &:hover > div > div,
    &:focus-within > div > div {
      transform: translateY(-3px);
    }
  }
`

const Sample = styled.div<{ $palette: (typeof palettes)[number] }>`
  background: ${({ $palette: p }) => p.bg};
  border: 1px solid ${({ $palette: p }) => p.border};
  padding: 16px 14px;
  border-radius: 9px;
  > div {
    display: grid;
    grid-template-columns: 20% 1fr;
    gap: 16px;
    background: ${({ $palette: p }) => p.paper};
    border-radius: ${({ $palette: p }) => p.radius / 2}px;
    border: 1px solid ${({ $palette: p }) => p.border};
    padding: 12px;
    color: ${({ $palette: p }) => p.ink};
    @media (prefers-reduced-motion: no-preference) {
      transition: transform 200ms ease;
    }
  }
  i,
  b {
    display: block;
    height: 4px;
    border-radius: 3px;
    background: currentColor;
    opacity: 0.24;
    margin: 7px 0;
  }
  b {
    opacity: 1;
    color: ${({ $palette: p }) => p.accent};
  }
  span:last-child b {
    width: 62%;
    height: 7px;
  }
  span:last-child i:last-child {
    width: 80%;
  }
  span:first-child {
    border-right: 1px solid ${({ $palette: p }) => p.border};
    padding-right: 8px;
  }
`

interface Props {
  active: string | number
  pending: string | number | null
  onActivate: (choice: string | number) => void
}

export default function ThemeGallery({ active, pending, onActivate }: Props) {
  return (
    <Grid>
      {palettes.map(p => {
        const name = t('console.themes.' + p.key)
        const selected = active === p.key
        return (
          <Tile key={p.key} data-mw-preset={p.key} data-active={selected}>
            <Sample $palette={p} aria-hidden="true">
              <div>
                <span>
                  <b />
                  <i />
                  <i />
                  <i />
                </span>
                <span>
                  <b />
                  <i />
                  <i />
                  <i />
                </span>
              </div>
            </Sample>
            <h3>{name}</h3>
            <p>{t('console.themes.' + p.key + '_desc')}</p>
            <footer>
              <a
                href={'/-/static/mw-preset-' + p.key + '.css'}
                target="_blank"
                rel="noopener noreferrer"
                aria-label={name + ' · ' + t('console.themes.source')}
              >
                {t('console.themes.source')}
              </a>
              <Styled.Button
                type="button"
                onClick={() => onActivate(p.key)}
                aria-label={t(selected ? 'console.themes.current' : 'console.themes.apply', { name })}
                disabled={selected || pending !== null}
              >
                {t(selected ? 'console.themes.active' : pending === p.key ? 'console.themes.activating' : 'console.themes.activate')}
              </Styled.Button>
              <Link to={'/console/themes?edit=new&preset=' + p.key} aria-label={name + ' · ' + t('console.themes.copy')}>
                {t('console.themes.copy')}
              </Link>
            </footer>
          </Tile>
        )
      })}
    </Grid>
  )
}
