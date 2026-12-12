(() => {
  const canvas = document.getElementById('vesper-mist');
  if (!canvas) return;

  const gl = canvas.getContext('webgl', {
    alpha: false,
    antialias: false,
    powerPreference: 'low-power',
  });

  if (!gl) return;

  const vertexSource = `
    attribute vec2 a_position;
    void main() {
      gl_Position = vec4(a_position, 0.0, 1.0);
    }
  `;

  // Strictly 2 colors (#050505 & #ffffff): Volumetric Monochrome Light Shafts + Film Grain
  const fragmentSource = `
    precision highp float;

    uniform vec2 u_resolution;
    uniform float u_time;
    uniform vec2 u_mouse;

    float hash(vec2 p) {
      p = fract(p * vec2(123.34, 456.21));
      p += dot(p, p + 45.32);
      return fract(p.x * p.y);
    }

    float noise(vec2 p) {
      vec2 i = floor(p);
      vec2 f = fract(p);
      vec2 u = f * f * (3.0 - 2.0 * f);
      return mix(
        mix(hash(i), hash(i + vec2(1.0, 0.0)), u.x),
        mix(hash(i + vec2(0.0, 1.0)), hash(i + vec2(1.0, 1.0)), u.x),
        u.y
      );
    }

    void main() {
      vec2 uv = gl_FragCoord.xy / u_resolution.xy;
      float aspect = u_resolution.x / max(u_resolution.y, 1.0);

      // Light source anchored above top-center; beam aims toward the cursor
      vec2 origin = vec2(0.5 + (u_mouse.x - 0.5) * 0.06, 1.18);
      vec2 delta = (uv - origin) * vec2(aspect, 1.0);
      vec2 toMouse = (u_mouse - origin) * vec2(aspect, 1.0);

      float dist = length(delta);
      float angle = atan(delta.y, delta.x);

      vec2 rayDir = delta / max(dist, 0.0001);
      vec2 aimDir = toMouse / max(length(toMouse), 0.0001);

      // Directional beam cone pointing toward the cursor
      float alignment = dot(rayDir, aimDir);
      float beamCone = smoothstep(0.45, 0.985, alignment);
      float beamFocus = 0.22 + 0.78 * pow(beamCone, 1.3);

      // Soft, slow-drifting volumetric light shafts
      float t = u_time * 0.16;
      float ray1 = noise(vec2(angle * 5.0 + t, dist * 0.75 - t * 0.45));
      float ray2 = noise(vec2(angle * 10.0 - t * 0.65, dist * 1.35 + t * 0.25));
      float rays = ray1 * 0.65 + ray2 * 0.35;

      // Vertical & radial falloff so rays dissolve cleanly into #050505
      float falloff = smoothstep(1.65, 0.12, dist) * smoothstep(0.02, 0.95, uv.y);
      float intensity = pow(rays, 1.35) * falloff * beamFocus * 0.24;

      // Subtle cursor ambient light
      vec2 mDelta = (uv - u_mouse) * vec2(aspect, 1.0);
      float cursorGlow = exp(-dot(mDelta, mDelta) * 5.0) * 0.04;

      // Pure #050505 base + pure #ffffff light
      float lum = 0.0196 + intensity + cursorGlow;

      // Crisp micro film grain to eliminate banding
      float grain = (hash(gl_FragCoord.xy + fract(u_time * 10.0)) - 0.5) * 0.014;
      lum = clamp(lum + grain, 0.0196, 1.0);

      gl_FragColor = vec4(vec3(lum), 1.0);
    }
  `;

  function compileShader(type, source) {
    const shader = gl.createShader(type);
    gl.shaderSource(shader, source);
    gl.compileShader(shader);
    if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
      gl.deleteShader(shader);
      return null;
    }
    return shader;
  }

  const vs = compileShader(gl.VERTEX_SHADER, vertexSource);
  const fs = compileShader(gl.FRAGMENT_SHADER, fragmentSource);
  if (!vs || !fs) return;

  const program = gl.createProgram();
  gl.attachShader(program, vs);
  gl.attachShader(program, fs);
  gl.linkProgram(program);
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) return;

  gl.useProgram(program);

  const buffer = gl.createBuffer();
  gl.bindBuffer(gl.ARRAY_BUFFER, buffer);
  gl.bufferData(
    gl.ARRAY_BUFFER,
    new Float32Array([-1, -1, 1, -1, -1, 1, -1, 1, 1, -1, 1, 1]),
    gl.STATIC_DRAW
  );

  const posLoc = gl.getAttribLocation(program, 'a_position');
  gl.enableVertexAttribArray(posLoc);
  gl.vertexAttribPointer(posLoc, 2, gl.FLOAT, false, 0, 0);

  const uResolution = gl.getUniformLocation(program, 'u_resolution');
  const uTime = gl.getUniformLocation(program, 'u_time');
  const uMouse = gl.getUniformLocation(program, 'u_mouse');

  let width = 0;
  let height = 0;
  function resize() {
    const dpr = Math.min(window.devicePixelRatio || 1, 1.5);
    width = Math.floor(window.innerWidth * dpr);
    height = Math.floor(window.innerHeight * dpr);
    canvas.width = width;
    canvas.height = height;
    gl.viewport(0, 0, width, height);
  }
  resize();
  window.addEventListener('resize', resize, { passive: true });

  const targetMouse = { x: 0.5, y: 0.65 };
  const currentMouse = { x: 0.5, y: 0.65 };

  window.addEventListener(
    'pointermove',
    (e) => {
      targetMouse.x = e.clientX / Math.max(window.innerWidth, 1);
      targetMouse.y = 1.0 - e.clientY / Math.max(window.innerHeight, 1);
    },
    { passive: true }
  );

  const motionQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
  let manualPaused = false;
  let rafId = null;
  let elapsed = 4.0;
  let lastFrameTime = performance.now();

  function renderFrame(now) {
    const dt = Math.min((now - lastFrameTime) / 1000, 0.1);
    lastFrameTime = now;

    const isAnimated = !motionQuery.matches && !manualPaused;
    if (isAnimated) {
      elapsed += dt;
    }

    currentMouse.x += (targetMouse.x - currentMouse.x) * 0.05;
    currentMouse.y += (targetMouse.y - currentMouse.y) * 0.05;

    gl.uniform2f(uResolution, width, height);
    gl.uniform1f(uTime, elapsed);
    gl.uniform2f(uMouse, currentMouse.x, currentMouse.y);

    gl.drawArrays(gl.TRIANGLES, 0, 6);

    if (isAnimated) {
      rafId = requestAnimationFrame(renderFrame);
    } else {
      rafId = null;
    }
  }

  function syncLoop() {
    if (!motionQuery.matches && !manualPaused) {
      if (!rafId) {
        lastFrameTime = performance.now();
        rafId = requestAnimationFrame(renderFrame);
      }
    } else {
      if (rafId) {
        cancelAnimationFrame(rafId);
        rafId = null;
      }
      renderFrame(performance.now());
    }
  }

  motionQuery.addEventListener('change', syncLoop);
  syncLoop();

  window.VesperMist = {
    toggle() {
      manualPaused = !manualPaused;
      syncLoop();
      return manualPaused;
    },
    isPaused() {
      return manualPaused;
    },
  };
})();
