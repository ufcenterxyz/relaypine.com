"use client";
import { useEffect, useId, useRef, useState } from "react";
import { Button, Input, InputOtp } from "@heroui/react";
import { useRouter } from "next/navigation";
import { api, ApiError } from "@/lib/api";
import { BrandMark, BusyButton, Dialog, ErrorBox } from "./shared";
import type { LandingCopy } from "./marketing";
import { ArrowRight, Mail } from "lucide-react";

type Step = "email" | "code";
type CodeSent = {
  status: "code_sent";
  expires_in: number;
  resend_after: number;
};
type Verified = { status: "authenticated" };

// Both countdowns in this dialog read the same way: m:ss.
function clock(seconds: number) {
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

function requestError(error: unknown, w: LandingCopy["w"]) {
  if (!(error instanceof ApiError)) return w.requestFailed;
  switch (error.code) {
    case "rate_limited":
      return error.retryAfter
        ? w.rateLimitedFor.replace("{seconds}", String(error.retryAfter))
        : w.rateLimited;
    case "invalid_code":
      return w.invalidCode;
    case "expired_code":
      return w.expiredCode;
    case "email_unavailable":
      return w.emailUnavailable;
    case "forbidden":
      return w.forbidden;
    case "auth_unavailable":
      return w.authUnavailable;
    default:
      return w.requestFailed;
  }
}

export function AuthModal({
  onClose,
  copy,
}: {
  onClose: () => void;
  copy: LandingCopy;
}) {
  const { t, w, l } = copy;
  const router = useRouter();
  const [values, setValues] = useState({ name: "", email: "" });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const [busy, setBusy] = useState<"send" | "resend" | "verify" | null>(null);
  const [step, setStep] = useState<Step>("email");
  const [code, setCode] = useState("");
  const [sentEmail, setSentEmail] = useState("");
  const [resent, setResent] = useState(false);
  const [resendAt, setResendAt] = useState(0);
  const [expiresAt, setExpiresAt] = useState(0);
  const [now, setNow] = useState(0);
  const request = useRef<AbortController | null>(null);
  const codeInput = useRef<HTMLInputElement>(null);
  const emailInput = useRef<HTMLInputElement>(null);
  const errorBox = useRef<HTMLDivElement>(null);
  const codeHintId = useId();
  const codeErrorId = useId();
  const checking = step === "code";
  const resendSeconds = Math.max(0, Math.ceil((resendAt - now) / 1000));
  const expirySeconds = Math.max(0, Math.ceil((expiresAt - now) / 1000));
  const expiryTime = clock(expirySeconds);
  const resendTime = clock(resendSeconds);
  // The cooldown is not work in progress: the control stays a control, says
  // how long is left, and ignores a press until it can send again.
  const cooling = resendSeconds > 0;

  useEffect(() => () => request.current?.abort(), []);
  useEffect(() => {
    if (!busy) return;
    // Disabled loading buttons lose focus; keep Escape available during a request.
    const dismiss = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      event.preventDefault();
      event.stopPropagation();
      request.current?.abort();
      request.current = null;
      setBusy(null);
      onClose();
    };
    document.addEventListener("keydown", dismiss, true);
    return () => document.removeEventListener("keydown", dismiss, true);
  }, [busy, onClose]);
  useEffect(() => {
    if (step !== "code") return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [step]);
  // A failed submit moves focus to whatever explains it: the error box at the
  // top of the body, or the field the server refused. ErrorBox is announced
  // through role="alert" but has no tab stop of its own, so the wrapper that
  // holds it takes the focus.
  useEffect(() => {
    if (error) errorBox.current?.focus();
  }, [error]);
  useEffect(() => {
    if (errors.email) emailInput.current?.focus();
  }, [errors.email]);

  function cancelRequest() {
    request.current?.abort();
    request.current = null;
    setBusy(null);
  }
  function close() {
    cancelRequest();
    onClose();
  }
  function changeEmail() {
    cancelRequest();
    setStep("email");
    setCode("");
    setErrors({});
    setError("");
    setResent(false);
  }
  function isCurrent(controller: AbortController) {
    return request.current === controller && !controller.signal.aborted;
  }
  function finish(controller: AbortController) {
    if (!isCurrent(controller)) return;
    request.current = null;
    setBusy(null);
  }
  async function sendCode(resend = false) {
    if (request.current) return;
    if (resend && resendSeconds > 0) return;
    const next: Record<string, string> = {};
    const email = (resend ? sentEmail : values.email).trim().toLowerCase();
    if (!/^\S+@\S+\.\S+$/.test(email)) next.email = t.invalidEmail;
    setErrors(next);
    if (Object.keys(next).length) return;
    const controller = new AbortController();
    request.current = controller;
    setBusy(resend ? "resend" : "send");
    setError("");
    setResent(false);
    try {
      const result = await api<CodeSent>(
        "/api/auth/code",
        { email },
        "POST",
        controller.signal,
      );
      if (!isCurrent(controller)) return;
      if (result.status !== "code_sent") throw new Error("Unexpected response");
      const time = Date.now();
      setNow(time);
      setResendAt(time + (result.resend_after || 60) * 1000);
      setExpiresAt(time + (result.expires_in || 600) * 1000);
      setSentEmail(email);
      setCode("");
      setStep("code");
      setResent(resend);
      if (resend) codeInput.current?.focus();
    } catch (error) {
      if (!isCurrent(controller)) return;
      if (error instanceof ApiError && error.code === "invalid_email") {
        setErrors({ email: t.invalidEmail });
      } else {
        setError(requestError(error, w));
      }
      if (
        error instanceof ApiError &&
        error.code === "rate_limited" &&
        error.retryAfter
      ) {
        const time = Date.now();
        setNow(time);
        setResendAt(time + error.retryAfter * 1000);
      }
    } finally {
      finish(controller);
    }
  }
  async function verifyCode() {
    if (request.current || !checking) return;
    if (!/^\d{6}$/.test(code)) {
      setErrors({ code: w.incompleteCode });
      codeInput.current?.focus();
      return;
    }
    const controller = new AbortController();
    request.current = controller;
    setBusy("verify");
    setError("");
    setErrors({});
    setResent(false);
    let navigating = false;
    try {
      const result = await api<Verified>(
        "/api/auth/verify",
        { email: sentEmail, code },
        "POST",
        controller.signal,
      );
      if (!isCurrent(controller)) return;
      if (result.status === "authenticated") {
        router.push("/app");
        navigating = true;
        return;
      }
      throw new Error("Unexpected response");
    } catch (error) {
      if (!isCurrent(controller)) return;
      if (
        error instanceof ApiError &&
        ["invalid_code", "expired_code"].includes(error.code)
      ) {
        setErrors({ code: requestError(error, w) });
        if (error.code === "expired_code") setExpiresAt(0);
        codeInput.current?.focus();
      } else {
        setError(requestError(error, w));
      }
    } finally {
      if (!navigating) finish(controller);
    }
  }
  function submit(event: React.FormEvent) {
    event.preventDefault();
    if (checking) void verifyCode();
    else void sendCode();
  }
  const fieldClasses = {
    inputWrapper: "h-12 border border-default-200 shadow-none",
    label: "font-medium text-xs",
  };
  // One break opportunity, after the @, so a long address wraps between its
  // two halves instead of inside the domain.
  const at = sentEmail.indexOf("@");
  const address =
    at < 0 ? (
      sentEmail
    ) : (
      <>
        {sentEmail.slice(0, at + 1)}
        <wbr />
        {sentEmail.slice(at + 1)}
      </>
    );
  return (
    <Dialog
      isOpen
      onClose={close}
      size="md"
      className="rp-modal rp-auth-modal max-h-[85dvh]"
      classNames={{
        backdrop: "bg-[#080d16]/55",
        header: "rp-auth-header",
        body: "rp-auth-body",
        footer: "rp-auth-footer",
      }}
      title={checking ? w.verifyTitle : w.title}
      eyebrow={
        <span className="rp-auth-identity">
          {checking ? <span className="rp-brand-mark rp-auth-mark"><Mail size={20} /></span> : <BrandMark className="rp-auth-mark" />}
          <span>RelayPine</span>
        </span>
      }
      description={checking ? w.verifyDescription : w.description}
      onSubmit={submit}
      footer={
        <BusyButton
          className="h-12 w-full"
          endContent={<ArrowRight size={16} />}
          color="primary"
          type="submit"
          busy={busy === "send" || busy === "verify" || busy === "resend"}
        >
          {checking ? w.verify : w.sendCode}
        </BusyButton>
      }
    >
      <>
                {error && (
                  <div className="rp-auth-error" tabIndex={-1} ref={errorBox}>
                    <ErrorBox message={error} />
                  </div>
                )}
                {checking ? (
                  <>
                    <div className="rp-auth-recipient">
                      <p className="rp-auth-recipient-label">{w.codeSentTo}</p>
                      {/* The address is the one thing to check here, so it has
                          the row to itself and only wraps at the @. */}
                      <p className="rp-auth-address">{address}</p>
                      <Button
                        className="rp-auth-change"
                        size="sm"
                        variant="light"
                        onPress={changeEmail}
                      >
                        {w.changeEmail}
                      </Button>
                    </div>
                    <div>
                      <InputOtp
                        ref={(input: HTMLInputElement | null) => {
                          codeInput.current = input;
                          // HeroUI 2.8 labels the wrapper, so label its native OTP input too.
                          input?.setAttribute("aria-label", w.codeLabel);
                          input?.setAttribute(
                            "aria-invalid",
                            String(!!errors.code),
                          );
                          input?.setAttribute(
                            "aria-describedby",
                            errors.code ? codeErrorId : codeHintId,
                          );
                        }}
                        autoFocus
                        aria-label={w.codeLabel}
                        length={6}
                        variant="bordered"
                        color="primary"
                        inputMode="numeric"
                        autoComplete="one-time-code"
                        allowedKeys="^[0-9]*$"
                        pasteTransformer={(value) =>
                          value.replace(/[\s-]/g, "")
                        }
                        value={code}
                        onValueChange={(value) => {
                          setCode(value);
                          setErrors({});
                        }}
                        isReadOnly={busy === "verify"}
                        isInvalid={!!errors.code}
                        classNames={{
                          base: "w-full items-center",
                          segmentWrapper: "w-full justify-between gap-1.5",
                          segment:
                            "h-12 w-11 border border-default-200 bg-background text-xl font-medium shadow-none data-[active=true]:scale-100 sm:h-14 sm:w-12",
                          helperWrapper: "w-full px-0",
                          errorMessage: "text-sm leading-5",
                        }}
                      />
                      {errors.code && (
                        <p
                          id={codeErrorId}
                          role="alert"
                          className="mt-2 text-sm leading-5 text-danger"
                        >
                          {errors.code}
                        </p>
                      )}
                      {!errors.code && (
                        <p
                          id={codeHintId}
                          className="mt-2 text-center text-xs tabular-nums text-default-500"
                        >
                          {expirySeconds > 0
                            ? w.expiresIn.replace("{time}", expiryTime)
                            : w.expiredCode}
                        </p>
                      )}
                    </div>
                    {resent && (
                      <p
                        role="status"
                        className="text-xs leading-5 text-default-600"
                      >
                        {w.resent}
                      </p>
                    )}
                    <div className="text-center">
                      <p className="text-xs leading-5 text-default-500">
                        {w.inboxHelp}
                      </p>
                      {/* BusyButton writes aria-disabled from its own busy flag
                          after ...rest, so the cooldown's unavailable state is
                          set on the element here. The control stays a focusable
                          button that says how long is left. */}
                      <span
                        className="rp-auth-resend-wrap"
                        ref={(node) => {
                          const button = node?.querySelector("button");
                          if (!button) return;
                          if (cooling) button.setAttribute("aria-disabled", "true");
                          else if (!busy) button.removeAttribute("aria-disabled");
                        }}
                      >
                        <BusyButton
                          variant="bordered"
                          size="sm"
                          color="default"
                          className="rp-auth-resend mt-2 min-h-11 px-4 tabular-nums"
                          busy={busy === "resend" || busy === "verify"}
                          data-cooling={cooling || undefined}
                          onPress={() => {
                            if (!cooling) void sendCode(true);
                          }}
                        >
                          {cooling
                            ? l.resendIn.replace("{time}", resendTime)
                            : w.resend}
                        </BusyButton>
                      </span>
                    </div>
                  </>
                ) : (
                  <>
                    <Input
                      ref={emailInput}
                      variant="bordered"
                      labelPlacement="outside"
                      placeholder="you@company.com"
                      classNames={fieldClasses}
                      autoFocus
                      label={t.email}
                      type="email"
                      autoComplete="email"
                      maxLength={254}
                      value={values.email}
                      onValueChange={(email) => setValues({ ...values, email })}
                      isReadOnly={!!busy}
                      isInvalid={!!errors.email}
                      errorMessage={errors.email}
                    />
                    <p className="rp-auth-email-note">
                      {w.loginNote}
                    </p>
                    <p className="rp-auth-email-note">
                      {l.zeroBalance}
                    </p>
                  </>
                )}
      </>
    </Dialog>
  );
}
