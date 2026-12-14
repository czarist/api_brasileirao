import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { PortalApi, errorMessage } from './portal-api';

describe('PortalApi', () => {
  let api: PortalApi;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting()] });
    api = TestBed.inject(PortalApi);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('treats 401 on /me as signed out', async () => {
    const pending = api.loadMe();
    http.expectOne('/portal/api/me').flush({ code: 'unauthenticated' }, { status: 401, statusText: 'Unauthorized' });
    expect(await pending).toBeNull();
    expect(api.me()).toBeNull();
  });

  it('stores the account on success', async () => {
    const pending = api.loadMe();
    http.expectOne('/portal/api/me').flush({ login: 'octocat', daily_limit: 1000, used_today: 3 });
    expect((await pending)?.login).toBe('octocat');
    expect(api.me()?.used_today).toBe(3);
  });

  it('posts a key name and returns the secret', async () => {
    const pending = api.createKey('laptop');
    const req = http.expectOne('/portal/api/keys');
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({ name: 'laptop' });
    req.flush({ key: { id: 1, name: 'laptop', prefix: 'bra_12345678' }, secret: 'bra_secret' });
    expect((await pending).secret).toBe('bra_secret');
  });

  it('surfaces the server message for errors', async () => {
    const pending = api.createKey('third');
    http.expectOne('/portal/api/keys').flush(
      { code: 'key_limit', message: 'revoke a key before creating another' },
      { status: 409, statusText: 'Conflict' },
    );
    await expect(pending).rejects.toSatisfy((err: unknown) => errorMessage(err) === 'revoke a key before creating another');
  });

  it('clears the account on logout', async () => {
    api.me.set({ login: 'octocat' } as never);
    const pending = api.logout();
    http.expectOne('/auth/logout').flush(null, { status: 204, statusText: 'No Content' });
    await pending;
    expect(api.me()).toBeNull();
  });
});
