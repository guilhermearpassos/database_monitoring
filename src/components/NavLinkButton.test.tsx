import React from 'react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { fireEvent, render, screen } from '@testing-library/react';
import { buildAppHref, NavLinkButton } from './NavLinkButton';

const LocationProbe = () => {
  const loc = useLocation();
  return <div data-testid="location">{`${loc.pathname}${loc.search}`}</div>;
};

describe('NavLinkButton', () => {
  test('renders an anchor with href, navigates via SPA on plain left-click, and preserves native behavior on modifier clicks', () => {
    render(
      <MemoryRouter initialEntries={['/a/guilhermearpassos-sqlsights-app/deadlocks?server=localhost']}>
        <Routes>
          <Route
            path="*"
            element={
              <>
                <NavLinkButton to="/a/guilhermearpassos-sqlsights-app/query_metrics?server=localhost&queryHash=abc">
                  Query Profile
                </NavLinkButton>
                <LocationProbe />
              </>
            }
          />
        </Routes>
      </MemoryRouter>
    );

    const link = screen.getByRole('link', { name: 'Query Profile' });
    expect(link).toHaveAttribute(
      'href',
      '/a/guilhermearpassos-sqlsights-app/query_metrics?server=localhost&queryHash=abc'
    );

    // Ctrl+click should NOT prevent default or hijack SPA location (browser opens new tab)
    const ctrlAllowed = fireEvent.click(link, { ctrlKey: true, button: 0 });
    expect(ctrlAllowed).toBe(true);
    expect(screen.getByTestId('location')).toHaveTextContent(
      '/a/guilhermearpassos-sqlsights-app/deadlocks?server=localhost'
    );

    // Cmd+click (metaKey) should NOT prevent default or hijack SPA location
    const metaAllowed = fireEvent.click(link, { metaKey: true, button: 0 });
    expect(metaAllowed).toBe(true);
    expect(screen.getByTestId('location')).toHaveTextContent(
      '/a/guilhermearpassos-sqlsights-app/deadlocks?server=localhost'
    );

    // Plain left-click performs SPA navigation and calls preventDefault
    const plainAllowed = fireEvent.click(link, { button: 0 });
    expect(plainAllowed).toBe(false);
    expect(screen.getByTestId('location')).toHaveTextContent(
      '/a/guilhermearpassos-sqlsights-app/query_metrics?server=localhost&queryHash=abc'
    );
  });

  test('buildAppHref prefixes grafanaBootData.settings.appSubUrl without double-prefixing', () => {
    const g = globalThis as { grafanaBootData?: { settings?: { appSubUrl?: string } } };
    const prev = g.grafanaBootData;
    try {
      g.grafanaBootData = { settings: { appSubUrl: '/grafana/' } };
      expect(buildAppHref('/a/plugin/snapshots')).toBe('/grafana/a/plugin/snapshots');
      expect(buildAppHref('/grafana/a/plugin/snapshots')).toBe('/grafana/a/plugin/snapshots');
    } finally {
      g.grafanaBootData = prev;
    }
  });
});
