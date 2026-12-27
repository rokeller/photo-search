import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import App from '../src/App';
import PhotosLayout from '../src/layouts/PhotosLayout';
import ErrorPage from '../src/pages/ErrorPage';
import Home from '../src/pages/Home';
import { PhotoService } from '../src/services/PhotoService';
import { testRuntime } from './setup';

describe('app pages and routing', () => {
    beforeEach(() => {
        PhotoService.setFilter(undefined);
        window.history.replaceState({}, '', '/');
    });

    it('shows the login page to unauthenticated users and starts login redirect', async () => {
        const user = userEvent.setup();
        testRuntime.authenticated = false;
        testRuntime.msal.getActiveAccount.mockReturnValue(null);
        testRuntime.msal.getAccount.mockReturnValue({ username: 'photo-user' });
        render(<App />);

        expect(screen.getByText("You're not logged in.")).toBeInTheDocument();
        await user.click(screen.getByRole('button', { name: 'Login now' }));

        await waitFor(() => expect(testRuntime.msal.loginRedirect).toHaveBeenCalledOnce());
        expect(testRuntime.msal.setActiveAccount).toHaveBeenCalledWith({ username: 'photo-user' });
    });

    it('shows the home page to authenticated users', () => {
        render(<App />);
        expect(screen.getByRole('heading', { name: 'Welcome to Photo Search.' })).toBeInTheDocument();
    });

    it('renders search and recommendation routes and reloads search results after filter changes', async () => {
        const fetchMock = vi.fn().mockResolvedValue(
            new Response('{"items":[]}', { status: 200 }),
        );
        vi.stubGlobal('fetch', fetchMock);
        window.history.replaceState({}, '', '/photos/search/flowers');
        render(<App />);

        expect(await screen.findByText(/No photos found/)).toBeInTheDocument();
        await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1));
        PhotoService.setFilter({ minScoreSearch: 0.3 });
        await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));

        window.history.replaceState({}, '', '/photos/similar/photo-1');
        window.dispatchEvent(new PopStateEvent('popstate'));
        expect(await screen.findByText(/No photos found/)).toBeInTheDocument();
        await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3));
        expect(JSON.parse(String(fetchMock.mock.calls[2][1]?.body))).toMatchObject({ id: 'photo-1' });
    });

    it('renders a route error page with a GitHub issue link', async () => {
        window.history.replaceState({}, '', '/missing-route');
        render(<App />);

        expect(await screen.findByRole('heading', { name: 'Oops!' })).toBeInTheDocument();
        const reportLink = screen.getByRole('link', { name: /report an issue on GitHub/ });
        expect(reportLink).toHaveAttribute('href', expect.stringContaining('/issues/new?'));
        expect(screen.getByRole('link', { name: 'home page' })).toHaveAttribute('href', '/');
    });

    it('renders Home and PhotosLayout content independently', () => {
        const router = createMemoryRouter([{
            path: '/',
            element: <PhotosLayout />,
            children: [{ path: 'child', element: <span>child content</span> }],
        }], { initialEntries: ['/child'] });
        const { rerender } = render(<RouterProvider router={router} />);
        expect(screen.getByText('child content')).toBeInTheDocument();

        rerender(<Home />);
        expect(screen.getByText(/Use the search box on the top/)).toBeInTheDocument();
    });

    it('renders an explicit ErrorPage using the route error hook', async () => {
        const router = createMemoryRouter([{
            path: '/',
            loader: () => {
                throw new Error('loader failed');
            },
            errorElement: <ErrorPage />,
        }]);
        render(<RouterProvider router={router} />);

        expect(await screen.findByRole('heading', { name: 'Oops!' })).toBeInTheDocument();
        expect(screen.getByRole('link', { name: 'home page' })).toBeInTheDocument();
    });
});
