import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { Home } from './home';

describe('Home', () => {
  it('shows the configured limits and the failed sign-in notice', async () => {
    TestBed.configureTestingModule({
      imports: [Home],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    const http = TestBed.inject(HttpTestingController);
    const fixture = TestBed.createComponent(Home);
    fixture.componentRef.setInput('login', 'failed');
    fixture.detectChanges();
    http.expectOne('/portal/api/config').flush({
      api_url: 'https://api.example.com',
      key_daily_limit: 1000,
      anon_daily_limit: 0,
      max_keys: 3,
    });
    await new Promise((resolve) => setTimeout(resolve));
    await fixture.whenStable();
    const text = (fixture.nativeElement as HTMLElement).textContent ?? '';
    expect(text).toContain('GitHub sign-in did not finish');
    expect(text).toContain('1,000');
    expect(text).toContain('Requests without a key are refused');
    expect(text).toContain('https://api.example.com/api/v1/competitions');
    http.verify();
  });
});
