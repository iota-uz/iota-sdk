/**
 * Page Object for Two-Factor Authentication Setup Flow
 */

import { Page, expect } from '@playwright/test';
import { extractSecretFromOTPAuthURL, generateTOTPCode } from '../../helpers/totp';

export class TwoFactorSetupPage {
	constructor(private page: Page) {}

	/**
	 * Navigate to 2FA setup page
	 *
	 * @param nextURL - Optional next URL parameter
	 */
	async navigateTo(nextURL: string = '/') {
		const url = `/login/2fa/setup${nextURL ? `?next=${encodeURIComponent(nextURL)}` : ''}`;
		await this.page.goto(url);
		await expect(this.page).toHaveURL(new RegExp('/login/2fa/setup'));
	}

	/**
	 * Select 2FA method from method choice page
	 *
	 * @param method - The 2FA method ('totp', 'sms', or 'email')
	 */
	async selectMethod(method: 'totp' | 'sms' | 'email', password = 'TestPass123!') {
		const form = this.page.locator('form[action="/login/2fa/setup"]');
		await form.locator(`input[name="Method"][value="${method}"]`).check();
		const currentPassword = form.locator('[name="CurrentPassword"]');
		if (await currentPassword.isVisible()) {
			await currentPassword.fill(password);
		}
		await form.locator('button[type="submit"]').click();

		// Wait for navigation after form submission
		if (method === 'totp') {
			await expect(this.page).toHaveURL(/\/login\/2fa\/setup\/totp/);
		} else {
			await expect(this.page).toHaveURL(/\/login\/2fa\/setup\/otp/);
		}
	}

	/**
	 * Get QR code data URL from TOTP setup page
	 *
	 * @returns The QR code data URL
	 */
	async getQRCodeURL(): Promise<string> {
		const qrImage = this.page.locator('img[alt="QR Code"]');
		await expect(qrImage).toBeVisible();

		const src = await qrImage.getAttribute('src');
		if (!src) {
			throw new Error('QR code image has no src attribute');
		}

		return src;
	}

	/**
	 * Extract TOTP secret from QR code
	 * Since we can't decode QR from data URL easily, we extract from page attributes
	 *
	 * @returns The TOTP secret
	 */
	async extractTOTPSecret(): Promise<string> {
		const otpAuthDataEl = this.page.locator('[data-otp-auth-url]');
		if (await otpAuthDataEl.count()) {
			const otpAuthAttr = await otpAuthDataEl.first().getAttribute('data-otp-auth-url');
			if (otpAuthAttr) {
				return extractSecretFromOTPAuthURL(otpAuthAttr);
			}
		}

		const otpAuthInput = this.page.locator('input[name="OTPAuthURL"]');
		if (await otpAuthInput.count()) {
			const otpAuthURL = await otpAuthInput.first().inputValue();
			if (otpAuthURL) {
				return extractSecretFromOTPAuthURL(otpAuthURL);
			}
		}

		// Get the QR code data URL
		const qrCodeURL = await this.getQRCodeURL();

		// In a real implementation, we'd decode the QR code
		// For testing, we can extract the otpauth URL from page context or API
		// Here we'll use a workaround: generate the secret from visible URL params

		// Alternative: Look for otpauth:// URL in page source or attributes
		const pageContent = await this.page.content();

		// Try to extract otpauth:// URL pattern
		const otpauthMatch = pageContent.match(/otpauth:\/\/totp\/[^"'\s]+/);

		if (otpauthMatch) {
			const otpauthURL = otpauthMatch[0].replace(/&amp;/g, '&');
			return extractSecretFromOTPAuthURL(otpauthURL);
		}

		// If not found in HTML, we need another approach
		// For E2E tests, we might need to add a data attribute with the secret
		throw new Error('Could not extract TOTP secret from page');
	}

	/**
	 * Enter TOTP verification code
	 *
	 * @param code - The 6-digit TOTP code
	 */
	async enterTOTPCode(code: string) {
		await this.page.fill('input[name="Code"]', code);
		await this.page.click('button[type="submit"]');
	}

	/**
	 * Complete TOTP setup with auto-generated code
	 * Extracts secret and generates valid code automatically
	 */
	async completeTOTPSetup(): Promise<string[]> {
		const secret = await this.extractTOTPSecret();
		const code = generateTOTPCode(secret);

		await this.enterTOTPCode(code);

		// Wait for navigation or recovery codes page
		await this.page.waitForURL(/\/login\/2fa\/setup|\//, { timeout: 10000 });

		// Extract recovery codes if displayed
		return await this.getRecoveryCodes();
	}

	/**
	 * Enter OTP verification code
	 *
	 * @param code - The 6-digit OTP code
	 */
	async enterOTPCode(code: string) {
		await this.page.fill('input[name="Code"]', code);
		await this.page.click('button[type="submit"]');
	}

	/**
	 * Complete OTP setup with provided code
	 *
	 * @param code - The OTP code received via SMS/Email
	 */
	async completeOTPSetup(code: string) {
		await this.enterOTPCode(code);

		// Wait for success redirect
		await this.page.waitForURL(/\//, { timeout: 10000 });
	}

	/**
	 * Get recovery codes from setup complete page
	 *
	 * @returns Array of recovery codes
	 */
	async getRecoveryCodes(): Promise<string[]> {
		const recoveryCodeItems = this.page.locator('.select-all, [data-recovery-code], .recovery-code');

		const count = await recoveryCodeItems.count();
		if (count === 0) {
			return [];
		}

		const codes: string[] = [];
		const seen = new Set<string>();

		for (let i = 0; i < count; i++) {
			const text = (await recoveryCodeItems.nth(i).textContent())?.trim() ?? '';
			if (!text) {
				continue;
			}
				if (!/^[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}$/i.test(text)) {
					continue;
				}
			if (seen.has(text)) {
				continue;
			}
			seen.add(text);
			codes.push(text);
		}

		return codes;
	}

	/**
	 * Verify error message is displayed
	 *
	 * @param expectedError - Expected error message text (partial match)
	 */
	async expectErrorMessage(expectedError?: string) {
		const styledError = this.page.locator(
			'[data-flash="error"], .error-message, .bg-red-100, .text-red-500, .text-red-600'
		);
		if ((await styledError.count()) > 0) {
			await expect(styledError.first()).toBeVisible({ timeout: 5000 });
		} else {
			await expect(this.page.getByText(/invalid|error|failed|verification code/i).first()).toBeVisible({
				timeout: 5000,
			});
		}

		if (expectedError) {
			await expect(styledError.first()).toContainText(expectedError);
		}
	}

	/**
	 * Verify success message is displayed
	 *
	 * @param expectedMessage - Expected success message text (partial match)
	 */
	async expectSuccessMessage(expectedMessage?: string) {
		const successLocator = this.page.locator(
			'[data-flash="success"], .success-message, .bg-green-100, .text-green-600'
		);
		await expect(successLocator.first()).toBeVisible({ timeout: 5000 });

		if (expectedMessage) {
			await expect(successLocator.first()).toContainText(expectedMessage);
		}
	}

	/**
	 * Click "Resend Code" button (for OTP methods)
	 */
	async resendCode() {
		await this.page.click('button:has-text("Resend"), button[type="submit"]:has-text("Resend")');

		// Wait for success message
		await this.expectSuccessMessage();
	}

	/**
	 * Verify QR code is displayed
	 */
	async expectQRCodeVisible() {
		const qrImage = this.page.locator('img[alt="QR Code"]');
		await expect(qrImage).toBeVisible();
	}
}
