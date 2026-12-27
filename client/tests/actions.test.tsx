import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { describe, expect, it, vi } from 'vitest';
import LoginButton from '../src/components/LoginButton';
import { LogoutButton } from '../src/components/LogoutButton';
import { PhotoActions } from '../src/components/PhotoActions';
import { useConfirmAction } from '../src/services/ConfirmAction';
import { PhotoService } from '../src/services/PhotoService';
import { testRuntime } from './setup';

function CurrentPath() {
    const location = useLocation();
    return <output data-testid='current-path'>{location.pathname}</output>;
}

function ConfirmActionHarness() {
    const action = useConfirmAction({
        title: 'Confirm operation',
        message: 'Continue?',
        labelYes: 'Proceed',
        labelNo: 'Stay',
    });
    return (
        <>
            <button onClick={() => void action.confirm()}>Ask</button>
            <action.Dialog />
        </>
    );
}

describe('authentication buttons', () => {
    it('sets the active account after login when none is active', async () => {
        const user = userEvent.setup();
        testRuntime.msal.getActiveAccount.mockReturnValue(null);
        const account = { username: 'person@example.test' };
        testRuntime.msal.getAccount.mockReturnValue(account);
        render(<LoginButton />);

        await user.click(screen.getByRole('button', { name: 'Login now' }));

        await waitFor(() => expect(testRuntime.msal.setActiveAccount).toHaveBeenCalledWith(account));
        expect(testRuntime.msal.loginRedirect).toHaveBeenCalledOnce();
    });

    it('reports failed login and logout calls', async () => {
        const user = userEvent.setup();
        const logError = vi.spyOn(console, 'error').mockImplementation(() => undefined);
        testRuntime.msal.loginRedirect.mockRejectedValue(new Error('login failed'));
        const { rerender } = render(<LoginButton />);
        await user.click(screen.getByRole('button', { name: 'Login now' }));
        await waitFor(() => expect(logError).toHaveBeenCalledWith('login failed', expect.any(Error)));

        testRuntime.msal.clearCache.mockRejectedValue(new Error('logout failed'));
        rerender(<LogoutButton />);
        await user.click(screen.getByRole('button', { name: 'logout' }));
        await waitFor(() => expect(logError).toHaveBeenCalledWith('logout failed', expect.any(Error)));
    });

    it('clears the MSAL cache and reloads after logout', async () => {
        const user = userEvent.setup();
        const reload = vi.fn();
        vi.stubGlobal('location', { reload });
        render(<LogoutButton />);

        await user.click(screen.getByRole('button', { name: 'logout' }));

        await waitFor(() => expect(reload).toHaveBeenCalledOnce());
        expect(testRuntime.msal.clearCache).toHaveBeenCalledOnce();
    });
});

describe('confirmation action hook', () => {
    it('resolves true and false choices from the dialog', async () => {
        const user = userEvent.setup();
        render(<ConfirmActionHarness />);

        await user.click(screen.getByRole('button', { name: 'Ask' }));
        expect(screen.getByRole('dialog')).toHaveTextContent('Continue?');
        await user.click(screen.getByRole('button', { name: 'Proceed' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());

        await user.click(screen.getByRole('button', { name: 'Ask' }));
        await user.click(screen.getByRole('button', { name: 'Stay' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    });
});

describe('photo action menu', () => {
    it('filters on this day and navigates to similar photos', async () => {
        const user = userEvent.setup();
        const timestamp = new Date('2022-03-04T05:06:07.000Z');
        render(
            <MemoryRouter initialEntries={['/']}>
                <Routes>
                    <Route path='*' element={<><PhotoActions photoId='photo one' timestamp={timestamp} /><CurrentPath /></>} />
                </Routes>
            </MemoryRouter>,
        );

        await user.click(screen.getByRole('button', { name: 'more' }));
        await user.click(screen.getByText('Filter "On this day"'));
        expect(PhotoService.getFilter()?.onThisDay).toEqual(timestamp);

        await user.click(screen.getByRole('button', { name: 'more' }));
        await user.click(screen.getByText('Show similar'));
        await waitFor(() => expect(screen.getByTestId('current-path')).toHaveTextContent('/photos/similar/photo%20one'));
    });

    it('confirms before removing a photo from the index', async () => {
        const user = userEvent.setup();
        const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 202 }));
        vi.stubGlobal('fetch', fetchMock);
        render(
            <MemoryRouter>
                <PhotoActions photoId='photo-123' />
            </MemoryRouter>,
        );

        await user.click(screen.getByRole('button', { name: 'more' }));
        await user.click(screen.getByText('Remove from index'));
        expect(screen.getByRole('dialog')).toHaveTextContent('Please note that this will not delete the photo itself.');
        await user.click(screen.getByRole('button', { name: 'OK' }));

        await waitFor(() => expect(fetchMock).toHaveBeenCalledOnce());
        expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/photos/photo-123/index');
        expect(fetchMock.mock.calls[0][1]?.method).toBe('DELETE');
    });

    it('does not include the on-this-day action without a timestamp', async () => {
        const user = userEvent.setup();
        render(<MemoryRouter><PhotoActions photoId='photo-1' /></MemoryRouter>);

        await user.click(screen.getByRole('button', { name: 'more' }));
        expect(screen.queryByText('Filter "On this day"')).not.toBeInTheDocument();
        fireEvent.keyDown(document, { key: 'Escape' });
    });
});
