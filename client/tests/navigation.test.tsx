import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { describe, expect, it } from 'vitest';
import SearchBox from '../src/components/SearchBox';
import MainLayout from '../src/layouts/MainLayout';

function CurrentPath() {
    const location = useLocation();
    return <output data-testid='current-path'>{location.pathname}</output>;
}

describe('SearchBox', () => {
    function renderSearchBox(path: string) {
        return render(
            <MemoryRouter initialEntries={[path]}>
                <Routes>
                    <Route path='/' element={<><SearchBox /><CurrentPath /></>} />
                    <Route path='/photos/search/:query' element={<><SearchBox /><CurrentPath /></>} />
                </Routes>
            </MemoryRouter>,
        );
    }

    it('initializes from route parameters and navigates with an encoded query', async () => {
        const user = userEvent.setup();
        renderSearchBox('/photos/search/existing');
        const search = screen.getByRole('searchbox', { name: 'search' });
        expect(search).toHaveValue('existing');

        await user.clear(search);
        await user.type(search, 'red fox/tree?');
        fireEvent.keyDown(search, { key: 'Enter' });

        await waitFor(() => expect(screen.getByTestId('current-path'))
            .toHaveTextContent('/photos/search/red%20fox%2Ftree%3F'));
    });

    it('returns to the home path when the search query is empty', async () => {
        const user = userEvent.setup();
        renderSearchBox('/');
        const search = screen.getByRole('searchbox', { name: 'search' });

        await user.type(search, 'temporary');
        await user.clear(search);
        fireEvent.keyDown(search, { key: 'Enter' });

        await waitFor(() => expect(screen.getByTestId('current-path')).toHaveTextContent('/'));
    });
});

describe('MainLayout', () => {
    it('opens the mobile menu and filter dialog, then closes the dialog', async () => {
        const user = userEvent.setup();
        render(
            <MemoryRouter initialEntries={['/']}>
                <Routes>
                    <Route path='/' element={<MainLayout />} />
                </Routes>
            </MemoryRouter>,
        );

        expect(screen.getByText('Photo Search')).toBeInTheDocument();
        expect(screen.getByPlaceholderText('Search…')).toBeInTheDocument();
        expect(screen.getByText(/under-development/)).toBeInTheDocument();
        await user.click(screen.getByRole('button', { hidden: true, name: 'show more' }));
        await user.click(screen.getByText('Filters'));

        expect(screen.getByRole('dialog')).toHaveTextContent('Define filters to apply');
        await user.click(screen.getByRole('button', { name: 'Close' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    });
});
