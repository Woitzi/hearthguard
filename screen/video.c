// hearthguard-video: the video part of the remote screen.
//   grab    on the managed PC, as root: reads the picture that the graphics card is showing
//           (DRM/KMS), so it needs no help from the desktop, and compresses it (H.264)
//   decode  on the main PC: turns that back into pictures in shared memory
//   test    checks the way through the graphics card without root (see build.sh)
// hearthguard-screen and the app start it and pass on the data.
#define _GNU_SOURCE
#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <glob.h>
#include <linux/dma-buf.h>
#include <poll.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <time.h>
#include <unistd.h>

#include <EGL/egl.h>
#include <EGL/eglext.h>
#include <GLES3/gl3.h>
#include <GLES2/gl2ext.h>
#include <drm_fourcc.h>
#ifndef EGL_DRM_RENDER_NODE_FILE_EXT
#define EGL_DRM_RENDER_NODE_FILE_EXT 0x3377
#endif
#include <libavcodec/avcodec.h>
#include <x264.h>
#include <xf86drm.h>
#include <xf86drmMode.h>

static int64_t now_us(void) {
  struct timespec t;
  clock_gettime(CLOCK_MONOTONIC, &t);
  return t.tv_sec * 1000000LL + t.tv_nsec / 1000;
}

static void die(const char *fmt, ...) {
  va_list a;
  va_start(a, fmt);
  vfprintf(stderr, fmt, a);
  va_end(a);
  fputc('\n', stderr);
  exit(1);
}

static void write_all(int fd, const void *p, size_t n) {
  while (n > 0) {
    ssize_t w = write(fd, p, n);
    if (w < 0 && errno == EINTR) continue;
    if (w <= 0) exit(0); // nobody is listening any more
    p = (const char *)p + w, n -= w;
  }
}

static int read_all(int fd, void *p, size_t n) {
  while (n > 0) {
    ssize_t r = read(fd, p, n);
    if (r < 0 && errno == EINTR) continue;
    if (r <= 0) return 0;
    p = (char *)p + r, n -= r;
  }
  return 1;
}

// ── The picture as the graphics card has it ──

typedef struct {
  uint32_t width, height, format;
  uint64_t modifier;
  int has_modifier, planes;
  int fd[4];
  uint32_t offset[4], pitch[4];
  uint32_t x, y, w, h; // the part that is shown
} Buffer;

static void close_buffer(Buffer *b) {
  for (int i = 0; i < b->planes; i++)
    if (b->fd[i] >= 0) close(b->fd[i]);
}

// ── Conversion by the graphics card ──

static struct {
  EGLDisplay (*GetPlatformDisplay)(EGLenum, void *, const EGLint *);
  EGLBoolean (*Initialize)(EGLDisplay, EGLint *, EGLint *);
  EGLBoolean (*BindAPI)(EGLenum);
  EGLBoolean (*ChooseConfig)(EGLDisplay, const EGLint *, EGLConfig *, EGLint, EGLint *);
  EGLContext (*CreateContext)(EGLDisplay, EGLConfig, EGLContext, const EGLint *);
  EGLBoolean (*MakeCurrent)(EGLDisplay, EGLSurface, EGLSurface, EGLContext);
  void *(*GetProcAddress)(const char *);
  const char *(*QueryString)(EGLDisplay, EGLint);
  PFNEGLQUERYDEVICESEXTPROC QueryDevices;
  PFNEGLQUERYDEVICESTRINGEXTPROC QueryDeviceString;
  PFNEGLCREATEIMAGEKHRPROC CreateImage;
  PFNEGLDESTROYIMAGEKHRPROC DestroyImage;
} egl;

#define GL_FUNCS(X) \
  X(PFNGLGETSTRINGPROC, GetString) X(PFNGLGETERRORPROC, GetError) X(PFNGLCREATESHADERPROC, CreateShader) \
  X(PFNGLSHADERSOURCEPROC, ShaderSource) X(PFNGLCOMPILESHADERPROC, CompileShader) X(PFNGLGETSHADERIVPROC, GetShaderiv) \
  X(PFNGLGETSHADERINFOLOGPROC, GetShaderInfoLog) X(PFNGLCREATEPROGRAMPROC, CreateProgram) X(PFNGLATTACHSHADERPROC, AttachShader) \
  X(PFNGLLINKPROGRAMPROC, LinkProgram) X(PFNGLGETPROGRAMIVPROC, GetProgramiv) X(PFNGLUSEPROGRAMPROC, UseProgram) \
  X(PFNGLGETUNIFORMLOCATIONPROC, GetUniformLocation) X(PFNGLUNIFORM4FPROC, Uniform4f) X(PFNGLUNIFORM2FPROC, Uniform2f) \
  X(PFNGLGENTEXTURESPROC, GenTextures) X(PFNGLBINDTEXTUREPROC, BindTexture) X(PFNGLTEXPARAMETERIPROC, TexParameteri) \
  X(PFNGLTEXSTORAGE2DPROC, TexStorage2D) X(PFNGLDELETETEXTURESPROC, DeleteTextures) X(PFNGLGENFRAMEBUFFERSPROC, GenFramebuffers) \
  X(PFNGLBINDFRAMEBUFFERPROC, BindFramebuffer) X(PFNGLFRAMEBUFFERTEXTURE2DPROC, FramebufferTexture2D) \
  X(PFNGLCHECKFRAMEBUFFERSTATUSPROC, CheckFramebufferStatus) X(PFNGLVIEWPORTPROC, Viewport) X(PFNGLDRAWARRAYSPROC, DrawArrays) \
  X(PFNGLREADPIXELSPROC, ReadPixels) X(PFNGLPIXELSTOREIPROC, PixelStorei) X(PFNGLGENVERTEXARRAYSPROC, GenVertexArrays) \
  X(PFNGLBINDVERTEXARRAYPROC, BindVertexArray) X(PFNGLTEXSUBIMAGE2DPROC, TexSubImage2D) X(PFNGLFINISHPROC, Finish)
static struct {
#define X(t, n) t n;
  GL_FUNCS(X)
#undef X
  PFNGLEGLIMAGETARGETTEXTURE2DOESPROC ImageTargetTexture2D;
} gl;

typedef struct {
  EGLDisplay dpy;
  GLuint program, out_tex, fbo;
  GLint u_size, u_part;
  int w, h, software;
  char name[128];
} Gpu;

// NV12 in one go: four bytes per pixel of the target, first the brightness, below it the colors
// at half size.
static const char *vertex = "#version 300 es\nvoid main() {\n"
  "  gl_Position = vec4(vec2((gl_VertexID << 1) & 2, gl_VertexID & 2) * 2.0 - 1.0, 0.0, 1.0);\n}\n";
static const char *fragment = "#version 300 es\n#extension GL_OES_EGL_image_external_essl3 : require\n"
  "precision highp float; precision highp int;\n"
  "uniform highp samplerExternalOES pic; uniform vec2 size; uniform vec4 part; out vec4 o;\n"
  "vec3 at(float x, float y) { return texture(pic, part.xy + vec2(x, y) / size * part.zw).rgb; }\n"
  "float Y(vec3 c) { return 0.0625 + dot(c, vec3(0.18259, 0.61423, 0.06201)); }\n"
  "vec2 UV(vec3 c) { return vec2(dot(c, vec3(-0.10064, -0.33857, 0.43922)), dot(c, vec3(0.43922, -0.39894, -0.04027))) + 0.50196; }\n"
  "void main() {\n"
  "  vec2 p = floor(gl_FragCoord.xy); float x = p.x * 4.0;\n"
  "  if (p.y < size.y) { float y = p.y + 0.5;\n"
  "    o = vec4(Y(at(x + 0.5, y)), Y(at(x + 1.5, y)), Y(at(x + 2.5, y)), Y(at(x + 3.5, y)));\n"
  "  } else { float y = (p.y - size.y) * 2.0 + 1.0; o = vec4(UV(at(x + 1.0, y)), UV(at(x + 3.0, y))); }\n}\n";

static GLuint shader(GLenum kind, const char *src) {
  GLuint s = gl.CreateShader(kind);
  GLint ok = 0;
  gl.ShaderSource(s, 1, &src, NULL);
  gl.CompileShader(s);
  gl.GetShaderiv(s, GL_COMPILE_STATUS, &ok);
  if (!ok) {
    char log[512] = "";
    gl.GetShaderInfoLog(s, sizeof log, NULL, log);
    fprintf(stderr, "shader: %s\n", log);
    return 0;
  }
  return s;
}

static int load_egl(void) {
  static int state;
  if (state) return state > 0;
  state = -1;
  void *lib = dlopen("libEGL.so.1", RTLD_NOW | RTLD_GLOBAL);
  if (!lib) return 0;
#define L(n) if (!(*(void **)&egl.n = dlsym(lib, "egl" #n))) return 0;
  L(Initialize) L(BindAPI) L(ChooseConfig) L(CreateContext) L(MakeCurrent) L(GetProcAddress) L(QueryString)
#undef L
#define P(n, s) if (!(*(void **)&egl.n = egl.GetProcAddress(s))) return 0;
  P(GetPlatformDisplay, "eglGetPlatformDisplayEXT") P(QueryDevices, "eglQueryDevicesEXT") P(QueryDeviceString, "eglQueryDeviceStringEXT")
  P(CreateImage, "eglCreateImageKHR") P(DestroyImage, "eglDestroyImageKHR")
#undef P
  state = 1;
  return 1;
}

// open_gpu takes the graphics card with this device file, card or render node.
static int open_gpu(Gpu *g, const char *card) {
  memset(g, 0, sizeof *g);
  if (!load_egl()) return 0;
  EGLDeviceEXT dev[16];
  EGLint n = 0;
  egl.QueryDevices(16, dev, &n);
  for (int i = 0; i < n; i++) {
    const char *ext = egl.QueryDeviceString(dev[i], EGL_EXTENSIONS), *a = NULL, *b = NULL;
    if (ext && strstr(ext, "EGL_EXT_device_drm")) a = egl.QueryDeviceString(dev[i], EGL_DRM_DEVICE_FILE_EXT);
    if (ext && strstr(ext, "EGL_EXT_device_drm_render_node")) b = egl.QueryDeviceString(dev[i], EGL_DRM_RENDER_NODE_FILE_EXT);
    if (!(a && !strcmp(a, card)) && !(b && !strcmp(b, card))) continue;
    g->dpy = egl.GetPlatformDisplay(EGL_PLATFORM_DEVICE_EXT, dev[i], NULL);
    if (!g->dpy || !egl.Initialize(g->dpy, NULL, NULL)) continue;
    const char *de = egl.QueryString(g->dpy, EGL_EXTENSIONS);
    if (!de || !strstr(de, "EGL_EXT_image_dma_buf_import") || !strstr(de, "EGL_KHR_surfaceless_context")) continue;
    egl.BindAPI(EGL_OPENGL_ES_API);
    EGLint cattr[] = {EGL_SURFACE_TYPE, EGL_PBUFFER_BIT, EGL_RENDERABLE_TYPE, EGL_OPENGL_ES3_BIT, EGL_NONE}, count = 0;
    EGLint xattr[] = {EGL_CONTEXT_CLIENT_VERSION, 3, EGL_NONE};
    EGLConfig conf = NULL;
    egl.ChooseConfig(g->dpy, cattr, &conf, 1, &count);
    EGLContext ctx = egl.CreateContext(g->dpy, count ? conf : NULL, EGL_NO_CONTEXT, xattr);
    if (!ctx || !egl.MakeCurrent(g->dpy, EGL_NO_SURFACE, EGL_NO_SURFACE, ctx)) continue;
#define X(t, f) if (!(*(void **)&gl.f = egl.GetProcAddress("gl" #f))) return 0;
    GL_FUNCS(X)
#undef X
    if (!(*(void **)&gl.ImageTargetTexture2D = egl.GetProcAddress("glEGLImageTargetTexture2DOES"))) return 0;
    snprintf(g->name, sizeof g->name, "%s", (const char *)gl.GetString(GL_RENDERER));
    g->software = strstr(g->name, "llvmpipe") || strstr(g->name, "softpipe");
    GLuint v = shader(GL_VERTEX_SHADER, vertex), f = shader(GL_FRAGMENT_SHADER, fragment), vao;
    if (!v || !f) return 0;
    g->program = gl.CreateProgram();
    gl.AttachShader(g->program, v);
    gl.AttachShader(g->program, f);
    gl.LinkProgram(g->program);
    GLint ok = 0;
    gl.GetProgramiv(g->program, GL_LINK_STATUS, &ok);
    if (!ok) return 0;
    gl.UseProgram(g->program);
    g->u_size = gl.GetUniformLocation(g->program, "size");
    g->u_part = gl.GetUniformLocation(g->program, "part");
    gl.GenVertexArrays(1, &vao);
    gl.BindVertexArray(vao);
    gl.GenFramebuffers(1, &g->fbo);
    gl.PixelStorei(GL_PACK_ALIGNMENT, 4);
    return 1;
  }
  return 0;
}

static int gpu_convert(Gpu *g, const Buffer *b, int w, int h, uint8_t *nv12) {
  EGLint a[64];
  int n = 0;
#define A(k, v) a[n++] = (k), a[n++] = (EGLint)(v)
  A(EGL_WIDTH, b->width); A(EGL_HEIGHT, b->height); A(EGL_LINUX_DRM_FOURCC_EXT, b->format);
  static const EGLint keys[4][5] = {
#define K(i) {EGL_DMA_BUF_PLANE##i##_FD_EXT, EGL_DMA_BUF_PLANE##i##_OFFSET_EXT, EGL_DMA_BUF_PLANE##i##_PITCH_EXT, \
              EGL_DMA_BUF_PLANE##i##_MODIFIER_LO_EXT, EGL_DMA_BUF_PLANE##i##_MODIFIER_HI_EXT}
    K(0), K(1), K(2), K(3)};
  for (int i = 0; i < b->planes; i++) {
    A(keys[i][0], b->fd[i]); A(keys[i][1], b->offset[i]); A(keys[i][2], b->pitch[i]);
    if (b->has_modifier) { A(keys[i][3], b->modifier & 0xffffffff); A(keys[i][4], b->modifier >> 32); }
  }
  a[n] = EGL_NONE;
  EGLImageKHR img = egl.CreateImage(g->dpy, EGL_NO_CONTEXT, EGL_LINUX_DMA_BUF_EXT, NULL, a);
  if (!img) return 0;
  while (gl.GetError()) {}
  if (g->w != w || g->h != h) {
    if (g->out_tex) gl.DeleteTextures(1, &g->out_tex);
    gl.GenTextures(1, &g->out_tex);
    gl.BindTexture(GL_TEXTURE_2D, g->out_tex);
    gl.TexStorage2D(GL_TEXTURE_2D, 1, GL_RGBA8, w / 4, h * 3 / 2);
    gl.BindFramebuffer(GL_FRAMEBUFFER, g->fbo);
    gl.FramebufferTexture2D(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_TEXTURE_2D, g->out_tex, 0);
    if (gl.CheckFramebufferStatus(GL_FRAMEBUFFER) != GL_FRAMEBUFFER_COMPLETE) { egl.DestroyImage(g->dpy, img); return 0; }
    g->w = w, g->h = h;
  }
  GLuint tex;
  gl.GenTextures(1, &tex);
  gl.BindTexture(GL_TEXTURE_EXTERNAL_OES, tex);
  gl.TexParameteri(GL_TEXTURE_EXTERNAL_OES, GL_TEXTURE_MIN_FILTER, GL_LINEAR);
  gl.TexParameteri(GL_TEXTURE_EXTERNAL_OES, GL_TEXTURE_MAG_FILTER, GL_LINEAR);
  gl.TexParameteri(GL_TEXTURE_EXTERNAL_OES, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
  gl.TexParameteri(GL_TEXTURE_EXTERNAL_OES, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
  gl.ImageTargetTexture2D(GL_TEXTURE_EXTERNAL_OES, img);
  gl.Viewport(0, 0, w / 4, h * 3 / 2);
  gl.Uniform2f(g->u_size, w, h);
  gl.Uniform4f(g->u_part, (float)b->x / b->width, (float)b->y / b->height, (float)b->w / b->width, (float)b->h / b->height);
  gl.DrawArrays(GL_TRIANGLES, 0, 3);
  gl.ReadPixels(0, 0, w / 4, h * 3 / 2, GL_RGBA, GL_UNSIGNED_BYTE, nv12);
  int ok = gl.GetError() == GL_NO_ERROR;
  gl.DeleteTextures(1, &tex);
  egl.DestroyImage(g->dpy, img);
  return ok;
}

// ── Conversion by the processor, for virtual machines without a real graphics card ──

static int cpu_convert(const Buffer *b, int w, int h, uint8_t *nv12) {
  int r, bl; // position of red and blue
  switch (b->format) {
  case DRM_FORMAT_XRGB8888: case DRM_FORMAT_ARGB8888: r = 2, bl = 0; break;
  case DRM_FORMAT_XBGR8888: case DRM_FORMAT_ABGR8888: r = 0, bl = 2; break;
  default: return 0;
  }
  if (b->has_modifier && b->modifier != DRM_FORMAT_MOD_LINEAR) return 0;
  size_t size = b->offset[0] + (size_t)b->pitch[0] * b->height;
  uint8_t *map = mmap(NULL, size, PROT_READ, MAP_SHARED, b->fd[0], 0);
  if (map == MAP_FAILED) return 0;
  struct dma_buf_sync s = {DMA_BUF_SYNC_START | DMA_BUF_SYNC_READ};
  ioctl(b->fd[0], DMA_BUF_IOCTL_SYNC, &s);
  static uint32_t *line[2];
  static int have;
  if (have < w) {
    for (int i = 0; i < 2; i++) line[i] = realloc(line[i], w * 4 + 64);
    have = w;
  }
  for (int y = 0; y < h; y += 2) {
    for (int k = 0; k < 2; k++) {
      const uint32_t *src = (const uint32_t *)(map + b->offset[0] + (size_t)(b->y + (uint64_t)(y + k) * b->h / h) * b->pitch[0]) + b->x;
      if ((uint32_t)w == b->w) memcpy(line[k], src, w * 4);
      else for (int x = 0; x < w; x++) line[k][x] = src[(uint64_t)x * b->w / w];
      const uint8_t *p = (const uint8_t *)line[k];
      uint8_t *o = nv12 + (size_t)(y + k) * w;
      for (int x = 0; x < w; x++) o[x] = (47 * p[4 * x + r] + 157 * p[4 * x + 1] + 16 * p[4 * x + bl] + 4224) >> 8;
    }
    const uint8_t *p = (const uint8_t *)line[0], *q = (const uint8_t *)line[1];
    uint8_t *o = nv12 + (size_t)w * h + (size_t)y / 2 * w;
    for (int x = 0; x < w; x += 2) {
#define S(c) (p[4 * x + c] + p[4 * x + 4 + c] + q[4 * x + c] + q[4 * x + 4 + c])
      int R = S(r), G = S(1), B = S(bl);
#undef S
      o[x] = (-26 * R - 86 * G + 112 * B + 131584) >> 10;
      o[x + 1] = (112 * R - 102 * G - 10 * B + 131584) >> 10;
    }
  }
  s.flags = DMA_BUF_SYNC_END | DMA_BUF_SYNC_READ;
  ioctl(b->fd[0], DMA_BUF_IOCTL_SYNC, &s);
  munmap(map, size);
  return 1;
}

// ── Monitors ──

typedef struct {
  int card, gpu; // index in cards
  uint32_t crtc, plane, cursor;
  char name[32];
  int w, h;
} Output;

static struct { int fd; char path[32]; Gpu gpu; int gpu_state; } cards[8];
static Output outputs[16];
static int card_count, output_count;
static uint32_t src_ids[16][4]; // of the properties SRC_* of the plane of an output

static uint64_t prop(int fd, uint32_t obj, uint32_t type, const char *name, uint64_t missing) {
  uint64_t v = missing;
  drmModeObjectPropertiesPtr ps = drmModeObjectGetProperties(fd, obj, type);
  for (uint32_t i = 0; ps && i < ps->count_props; i++) {
    drmModePropertyPtr p = drmModeGetProperty(fd, ps->props[i]);
    if (p && !strcmp(p->name, name)) v = ps->prop_values[i];
    drmModeFreeProperty(p);
  }
  drmModeFreeObjectProperties(ps);
  return v;
}

// as in the kernel; libdrm only knows them since 2.4.112
static const char *connector_name(uint32_t type) {
  static const char *names[] = {"Unknown", "VGA", "DVI-I", "DVI-D", "DVI-A", "Composite", "SVIDEO", "LVDS", "Component", "DIN",
    "DP", "HDMI-A", "HDMI-B", "TV", "eDP", "Virtual", "DSI", "DPI", "Writeback", "SPI", "USB"};
  return type < sizeof names / sizeof *names ? names[type] : "Unknown";
}

static void find_outputs(void) {
  output_count = 0;
  memset(src_ids, 0, sizeof src_ids);
  if (!card_count) {
    glob_t g;
    if (glob("/dev/dri/card*", 0, NULL, &g) == 0)
      for (size_t i = 0; i < g.gl_pathc && card_count < 8; i++) {
        int fd = open(g.gl_pathv[i], O_RDWR | O_CLOEXEC);
        if (fd < 0) continue;
        drmDropMaster(fd); // opening it first makes a program the owner, the desktop has to be that
        if (drmSetClientCap(fd, DRM_CLIENT_CAP_UNIVERSAL_PLANES, 1)) { close(fd); continue; }
        drmSetClientCap(fd, DRM_CLIENT_CAP_ATOMIC, 1); // shows which part of a buffer is visible
        cards[card_count].fd = fd;
        snprintf(cards[card_count++].path, sizeof cards[0].path, "%s", g.gl_pathv[i]);
      }
  }
  for (int c = 0; c < card_count; c++) {
    int fd = cards[c].fd;
    drmModeResPtr res = drmModeGetResources(fd);
    drmModePlaneResPtr planes = drmModeGetPlaneResources(fd);
    for (int i = 0; res && planes && i < res->count_crtcs && output_count < 16; i++) {
      drmModeCrtcPtr crtc = drmModeGetCrtc(fd, res->crtcs[i]);
      if (crtc && crtc->mode_valid) {
        Output o = {.card = c, .crtc = crtc->crtc_id, .w = crtc->mode.hdisplay, .h = crtc->mode.vdisplay};
        for (uint32_t k = 0; k < planes->count_planes; k++) {
          drmModePlanePtr p = drmModeGetPlane(fd, planes->planes[k]);
          if (p && (p->possible_crtcs & (1u << i))) {
            uint64_t type = prop(fd, p->plane_id, DRM_MODE_OBJECT_PLANE, "type", 0);
            if (type == DRM_PLANE_TYPE_PRIMARY && (!o.plane || p->crtc_id == o.crtc)) o.plane = p->plane_id;
            if (type == DRM_PLANE_TYPE_CURSOR && (!o.cursor || p->crtc_id == o.crtc)) o.cursor = p->plane_id;
          }
          drmModeFreePlane(p);
        }
        for (int k = 0; k < res->count_connectors; k++) {
          drmModeConnectorPtr n = drmModeGetConnectorCurrent(fd, res->connectors[k]);
          if (n && n->connection == DRM_MODE_CONNECTED && prop(fd, n->connector_id, DRM_MODE_OBJECT_CONNECTOR, "CRTC_ID", 0) == o.crtc)
            snprintf(o.name, sizeof o.name, "%s-%u", connector_name(n->connector_type), n->connector_type_id);
          drmModeFreeConnector(n);
        }
        if (o.plane) outputs[output_count++] = o;
      }
      drmModeFreeCrtc(crtc);
    }
    drmModeFreePlaneResources(planes);
    drmModeFreeResources(res);
  }
}

static uint32_t current_fb(const Output *o) {
  drmModePlanePtr p = drmModeGetPlane(cards[o->card].fd, o->plane);
  uint32_t fb = p && p->crtc_id == o->crtc ? p->fb_id : 0;
  drmModeFreePlane(p);
  return fb;
}

// open_buffer gets hold of a picture; needs root.
static int open_buffer(const Output *o, uint32_t fb_id, Buffer *b) {
  int fd = cards[o->card].fd;
  memset(b, 0, sizeof *b);
  drmModeFB2Ptr f = drmModeGetFB2(fd, fb_id);
  if (!f) return 0;
  b->width = f->width, b->height = f->height, b->format = f->pixel_format, b->modifier = f->modifier;
  b->has_modifier = !!(f->flags & DRM_MODE_FB_MODIFIERS);
  int ok = f->handles[0] != 0;
  for (int i = 0; i < 4 && f->handles[i]; i++) {
    b->fd[i] = -1, b->offset[i] = f->offsets[i], b->pitch[i] = f->pitches[i];
    b->planes = i + 1;
    if (drmPrimeHandleToFD(fd, f->handles[i], DRM_CLOEXEC | DRM_RDWR, &b->fd[i]) && drmPrimeHandleToFD(fd, f->handles[i], DRM_CLOEXEC, &b->fd[i])) ok = 0;
  }
  for (int i = 0; i < 4; i++) { // every handle only once
    int again = !f->handles[i];
    for (int k = 0; k < i; k++) again |= f->handles[k] == f->handles[i];
    if (!again) drmIoctl(fd, DRM_IOCTL_GEM_CLOSE, &(struct drm_gem_close){.handle = f->handles[i]});
  }
  drmModeFreeFB2(f);
  if (!ok) { close_buffer(b); return 0; }
  uint64_t all[4] = {0, 0, (uint64_t)b->width << 16, (uint64_t)b->height << 16};
  const char *names[4] = {"SRC_X", "SRC_Y", "SRC_W", "SRC_H"};
  uint32_t *dst[4] = {&b->x, &b->y, &b->w, &b->h};
  drmModeObjectPropertiesPtr ps = drmModeObjectGetProperties(fd, o->plane, DRM_MODE_OBJECT_PLANE);
  int n = o - outputs;
  for (uint32_t i = 0; ps && i < ps->count_props; i++) {
    if (!src_ids[n][3]) {
      drmModePropertyPtr p = drmModeGetProperty(fd, ps->props[i]);
      for (int k = 0; p && k < 4; k++) if (!strcmp(p->name, names[k])) src_ids[n][k] = p->prop_id;
      drmModeFreeProperty(p);
    }
  }
  for (uint32_t i = 0; ps && i < ps->count_props; i++)
    for (int k = 0; k < 4; k++) if (src_ids[n][k] && ps->props[i] == src_ids[n][k]) all[k] = ps->prop_values[i];
  drmModeFreeObjectProperties(ps);
  for (int k = 0; k < 4; k++) *dst[k] = all[k] >> 16;
  if (!b->w || !b->h || b->x + b->w > b->width || b->y + b->h > b->height) b->x = b->y = 0, b->w = b->width, b->h = b->height;
  return 1;
}

// ── grab ──

enum { REFINE = 3 }; // so often an unchanged picture is sent again, it gets sharper each time

static x264_t *open_encoder(int w, int h, int kbps) {
  x264_param_t p;
  x264_param_default_preset(&p, "ultrafast", "zerolatency");
  long cores = sysconf(_SC_NPROCESSORS_ONLN);
  p.i_log_level = X264_LOG_ERROR;
  p.i_threads = cores < 2 ? 1 : cores / 2 > 8 ? 8 : cores / 2;
  p.i_width = w, p.i_height = h, p.i_csp = X264_CSP_NV12;
  p.i_fps_num = 60, p.i_fps_den = 1;
  p.i_keyint_max = X264_KEYINT_MAX_INFINITE;
  p.b_vfr_input = 0, p.b_repeat_headers = 1, p.b_annexb = 1;
  p.vui.i_colmatrix = p.vui.i_colorprim = p.vui.i_transfer = 1; // BT.709
  p.rc.i_rc_method = X264_RC_CRF;
  p.rc.f_rf_constant = 20;
  p.rc.i_vbv_max_bitrate = kbps;
  p.rc.i_vbv_buffer_size = kbps / 6;
  x264_param_apply_profile(&p, "main");
  return x264_encoder_open(&p);
}

static void put32(uint8_t *p, uint32_t v) { p[0] = v >> 24, p[1] = v >> 16, p[2] = v >> 8, p[3] = v; }

// message: kind, length, data – the same way as between the two PCs
static void message(char kind, const void *head, uint32_t nh, const void *data, uint32_t n) {
  uint8_t h[64] = {kind};
  put32(h + 1, nh + n);
  memcpy(h + 5, head, nh);
  write_all(1, h, 5 + nh);
  if (n) write_all(1, data, n);
}

static void send_outputs(int chosen) {
  char s[1024];
  int n = snprintf(s, sizeof s, "%d", chosen);
  for (int i = 0; i < output_count; i++) n += snprintf(s + n, sizeof s - n, " %s:%d:%d", outputs[i].name[0] ? outputs[i].name : "?", outputs[i].w, outputs[i].h);
  message('o', "", 0, s, n);
}

static int grab(int max_w, int kbps) {
  find_outputs();
  int chosen = 0, running = 0, want_key = 1, refine = 0, same_encoder_w = 0, same_encoder_h = 0;
  uint32_t seq = 0, acked = 0, last_fb = 0;
  int64_t last_grab = 0, last_change = 0, last_look = 0, last_problem = 0, last_pointer = 0, pointer_look = -1;
  int pointer_x = -1, pointer_y = -1, lost = 0;
  uint8_t *pic = NULL, *old = NULL;
  x264_t *enc = NULL;
  char cmd[256];
  size_t have = 0;
  fcntl(0, F_SETFL, O_NONBLOCK);
  send_outputs(chosen);
  for (;;) {
    struct pollfd pf = {0, POLLIN, 0};
    poll(&pf, 1, running ? 2 : 200);
    if (pf.revents) {
      ssize_t n = read(0, cmd + have, sizeof cmd - 1 - have);
      if (n == 0) return 0;
      if (n > 0) have += n;
      cmd[have] = 0;
      for (char *e; (e = strchr(cmd, '\n'));) {
        *e = 0;
        if (!strncmp(cmd, "ack ", 4)) acked = strtoul(cmd + 4, NULL, 10);
        else if (!strcmp(cmd, "key")) want_key = 1;
        else if (!strcmp(cmd, "go")) running = 1, want_key = 1, acked = seq; // what was on its way may have been thrown away
        else if (!strcmp(cmd, "pause")) running = 0, message('p', "", 0, "", 0);
        else if (!strncmp(cmd, "output ", 7)) chosen = atoi(cmd + 7), last_look = 0, last_fb = 0, want_key = 1;
        have -= e + 1 - cmd;
        memmove(cmd, e + 1, have + 1);
      }
      if (have == sizeof cmd - 1) have = 0;
    }
    int64_t t = now_us();
    if (!running) continue;
    if (t - last_look > 1000000) { // monitors come and go, and so does the desktop
      static Output before[16];
      int n = output_count, was = last_look == 0;
      memcpy(before, outputs, sizeof before);
      find_outputs();
      last_look = t;
      if (chosen >= output_count) chosen = 0, was = 1;
      if (was || n != output_count || memcmp(before, outputs, sizeof(Output) * n)) send_outputs(chosen);
    }
    if (!output_count) {
      if (t - last_problem > 1000000) message('n', "", 0, card_count ? "off" : "card", card_count ? 3 : 4), last_problem = t, lost = 1;
      continue;
    }
    if (outputs[chosen].cursor && t - last_pointer > 15000) { // the pointer is not part of the picture
      const Output *o = &outputs[chosen];
      int fd = cards[o->card].fd, x = -1, y = -1;
      last_pointer = t;
      drmModePlanePtr p = drmModeGetPlane(fd, o->cursor);
      if (p && p->fb_id && p->crtc_id == o->crtc) {
        static uint32_t ids[16][2];
        uint32_t *id = ids[chosen];
        if (last_look != pointer_look) memset(ids, 0, sizeof ids), pointer_look = last_look;
        drmModeObjectPropertiesPtr ps = drmModeObjectGetProperties(fd, o->cursor, DRM_MODE_OBJECT_PLANE);
        for (uint32_t i = 0; ps && !id[1] && i < ps->count_props; i++) {
          drmModePropertyPtr q = drmModeGetProperty(fd, ps->props[i]);
          if (q && !strcmp(q->name, "CRTC_X")) id[0] = q->prop_id;
          if (q && !strcmp(q->name, "CRTC_Y")) id[1] = q->prop_id;
          drmModeFreeProperty(q);
        }
        for (uint32_t i = 0; ps && i < ps->count_props; i++) {
          if (ps->props[i] == id[0]) x = (int)(int64_t)ps->prop_values[i];
          if (ps->props[i] == id[1]) y = (int)(int64_t)ps->prop_values[i];
        }
        drmModeFreeObjectProperties(ps);
        x = (int64_t)(x < 0 ? 0 : x) * 65535 / o->w, y = (int64_t)(y < 0 ? 0 : y) * 65535 / o->h;
      }
      drmModeFreePlane(p);
      if (x != pointer_x || y != pointer_y) {
        char text[32];
        pointer_x = x, pointer_y = y;
        message('c', "", 0, text, snprintf(text, sizeof text, "%d %d", x, y));
      }
    }
    if (seq - acked > 2) continue; // the connection is slower than the screen: wait instead of queueing
    const Output *o = &outputs[chosen];
    uint32_t fb = current_fb(o);
    if (!fb) {
      if (t - last_problem > 1000000) message('n', "", 0, "off", 3), last_problem = t, lost = 1;
      continue;
    }
    // A new buffer is a new picture. Without a compositor the same one is drawn into, so that has
    // to be looked at every now and then as well.
    int64_t pause = refine || t - last_change < 2000000 ? 50000 : 100000;
    if (!want_key && (fb == last_fb ? t - last_grab < pause : t - last_grab < 14000)) continue;
    Buffer b;
    if (!open_buffer(o, fb, &b)) {
      if (t - last_problem > 1000000) message('n', "", 0, "buffer", 6), last_problem = t, lost = 1;
      continue;
    }
    last_grab = t, last_fb = fb;
    int w = b.w, h = b.h;
    if (w > max_w) h = (int64_t)h * max_w / w, w = max_w;
    w &= ~7, h &= ~1;
    if (w != same_encoder_w || h != same_encoder_h) {
      if (enc) x264_encoder_close(enc);
      free(pic), free(old);
      pic = malloc((size_t)w * h * 3 / 2), old = calloc(1, (size_t)w * h * 3 / 2);
      enc = open_encoder(w, h, kbps);
      if (!enc || !pic || !old) die("encoder");
      same_encoder_w = w, same_encoder_h = h, want_key = 1;
    }
    int c = o->card;
    if (!cards[c].gpu_state) cards[c].gpu_state = open_gpu(&cards[c].gpu, cards[c].path) ? 1 : -1;
    Gpu *g = &cards[c].gpu;
    static int current = -1; // one context per card
    if (cards[c].gpu_state > 0 && current >= 0 && current != c) cards[c].gpu_state = open_gpu(g, cards[c].path) ? 1 : -1;
    if (cards[c].gpu_state > 0) current = c;
    int ok = 0;
    if (cards[c].gpu_state < 0 || g->software) ok = cpu_convert(&b, w, h, pic);
    if (!ok && cards[c].gpu_state > 0) ok = gpu_convert(g, &b, w, h, pic);
    if (!ok) ok = cpu_convert(&b, w, h, pic);
    uint32_t format = b.format;
    uint64_t modifier = b.modifier;
    close_buffer(&b);
    if (!ok) {
      if (t - last_problem > 1000000) {
        fprintf(stderr, "cannot read the picture: format %.4s modifier %llx, %s\n", (char *)&format, (unsigned long long)modifier, g->name);
        message('n', "", 0, "format", 6), last_problem = t, lost = 1;
      }
      continue;
    }
    if (lost) want_key = 1, lost = 0; // the other side shows a message instead of the picture
    if (memcmp(pic, old, (size_t)w * h * 3 / 2)) refine = REFINE, last_change = t;
    else if (want_key) refine = REFINE;
    else if (refine > 0) refine--;
    else continue;
    uint8_t *swap = old;
    x264_picture_t in, out;
    x264_picture_init(&in);
    in.i_type = want_key ? X264_TYPE_IDR : X264_TYPE_AUTO;
    in.i_pts = seq;
    in.img.i_csp = X264_CSP_NV12, in.img.i_plane = 2;
    in.img.plane[0] = pic, in.img.plane[1] = pic + (size_t)w * h;
    in.img.i_stride[0] = in.img.i_stride[1] = w;
    x264_nal_t *nal;
    int count, size = x264_encoder_encode(enc, &nal, &count, &in, &out);
    old = pic, pic = swap;
    if (size <= 0) continue;
    want_key = 0;
    uint8_t head[12];
    put32(head, ++seq);
    head[4] = w >> 8, head[5] = w, head[6] = h >> 8, head[7] = h;
    put32(head + 8, now_us() - t); // how long it took, for the display of the delay
    message('f', head, sizeof head, nal[0].p_payload, size);
  }
}

// ── decode ──

enum { SLOTS = 3 };

static uint8_t clip(int v) { return v < 0 ? 0 : v > 255 ? 255 : v; }

static void to_rgb(const AVFrame *f, uint32_t *out) {
#pragma omp parallel for num_threads(4)
  for (int y = 0; y < f->height; y++) {
    const uint8_t *Y = f->data[0] + (size_t)y * f->linesize[0], *U = f->data[1] + (size_t)(y / 2) * f->linesize[1], *V = f->data[2] + (size_t)(y / 2) * f->linesize[2];
    uint32_t *o = out + (size_t)y * f->width;
    for (int x = 0; x < f->width; x++) {
      int c = 298 * (Y[x] - 16) + 128, u = U[x >> 1] - 128, v = V[x >> 1] - 128;
      o[x] = 0xff000000u | clip((c + 459 * v) >> 8) << 16 | clip((c - 55 * u - 136 * v) >> 8) << 8 | clip((c + 541 * u) >> 8);
    }
  }
}

// decode reads frames (length, data) from standard input, writes the pictures into the shared
// memory on descriptor 3 (SLOTS pictures of slot_size bytes) and reports each one in a line.
static int decode(size_t slot_size) {
  uint8_t *mem = mmap(NULL, slot_size * SLOTS, PROT_READ | PROT_WRITE, MAP_SHARED, 3, 0);
  if (mem == MAP_FAILED) die("shared memory: %s", strerror(errno));
  const AVCodec *codec = avcodec_find_decoder(AV_CODEC_ID_H264);
  AVCodecContext *c = avcodec_alloc_context3(codec);
  c->flags |= AV_CODEC_FLAG_LOW_DELAY;
  c->thread_type = FF_THREAD_SLICE;
  c->thread_count = 4;
  av_log_set_level(AV_LOG_FATAL);
  if (avcodec_open2(c, codec, NULL) < 0) die("decoder");
  AVPacket *pkt = av_packet_alloc();
  AVFrame *f = av_frame_alloc();
  uint8_t h[4];
  int slot = 0;
  while (read_all(0, h, 4)) {
    uint32_t n = (uint32_t)h[0] << 24 | h[1] << 16 | h[2] << 8 | h[3];
    if (n > 32 << 20 || av_new_packet(pkt, n)) die("frame too large");
    if (!read_all(0, pkt->data, n)) break;
    int err = avcodec_send_packet(c, pkt), got = 0;
    av_packet_unref(pkt);
    while (!err && avcodec_receive_frame(c, f) == 0) {
      if ((size_t)f->width * f->height * 4 > slot_size || f->format != AV_PIX_FMT_YUV420P) die("picture too large");
      to_rgb(f, (uint32_t *)(mem + slot_size * slot));
      printf("%d %d %d\n", slot, f->width, f->height);
      slot = (slot + 1) % SLOTS, got = 1;
    }
    if (!got) puts("bad"); // the other side has to send a complete picture
    fflush(stdout);
  }
  return 0;
}

// ── test ──

// A picture that only the graphics card can read (in its own order of pixels) has to come out with
// the right colors in the right places.
static int test(const char *node) {
  Gpu g;
  if (!open_gpu(&g, node)) die("%s: no EGL", node);
  PFNEGLEXPORTDMABUFIMAGEQUERYMESAPROC query = egl.GetProcAddress("eglExportDMABUFImageQueryMESA");
  PFNEGLEXPORTDMABUFIMAGEMESAPROC export = egl.GetProcAddress("eglExportDMABUFImageMESA");
  EGLContext (*context)(void) = egl.GetProcAddress("eglGetCurrentContext");
  int W = 2560, H = 1440;
  uint32_t *px = malloc(W * H * 4);
  for (int y = 0; y < H; y++) for (int x = 0; x < W; x++) px[y * W + x] = y < H / 2 ? (x < W / 2 ? 0xff0000ff : 0xff00ff00) : (x < W / 2 ? 0xffff0000 : 0xffffffff);
  GLuint tex;
  gl.GenTextures(1, &tex);
  gl.BindTexture(GL_TEXTURE_2D, tex);
  gl.TexStorage2D(GL_TEXTURE_2D, 1, GL_RGBA8, W, H);
  EGLImageKHR img = egl.CreateImage(g.dpy, context(), EGL_GL_TEXTURE_2D_KHR, (EGLClientBuffer)(uintptr_t)tex, NULL);
  int fourcc = 0, planes = 0;
  Buffer b = {.width = W, .height = H, .has_modifier = 1, .w = W, .h = H};
  if (!img || !query || !export || !query(g.dpy, img, &fourcc, &planes, &b.modifier)) die("%s: cannot export", node);
  b.format = fourcc, b.planes = planes;
  if (!export(g.dpy, img, b.fd, (EGLint *)b.pitch, (EGLint *)b.offset)) die("%s: cannot export", node);
  for (int i = 1; i < planes; i++) if (b.fd[i] < 0) b.fd[i] = dup(b.fd[0]);
  // only now: NVIDIA moves the texture when it is exported
  gl.TexSubImage2D(GL_TEXTURE_2D, 0, 0, 0, W, H, GL_RGBA, GL_UNSIGNED_BYTE, px);
  gl.Finish();
  uint8_t *nv = malloc(W * H * 3 / 2);
  int64_t t = 0;
  for (int i = 0; i < 60; i++) {
    if (i == 10) t = now_us();
    if (!gpu_convert(&g, &b, W, H, nv)) die("%s: cannot read modifier %llx", node, (unsigned long long)b.modifier);
  }
  t = (now_us() - t) / 50;
  x264_t *enc = open_encoder(W, H, 25000);
  int64_t e = now_us();
  for (int i = 0; i < 30; i++) {
    x264_picture_t in, out;
    x264_picture_init(&in);
    for (int k = 0; k < W * H; k += 7) nv[k] += i; // everything changes
    in.i_pts = i, in.img.i_csp = X264_CSP_NV12, in.img.i_plane = 2, in.img.plane[0] = nv, in.img.plane[1] = nv + W * H, in.img.i_stride[0] = in.img.i_stride[1] = W;
    x264_nal_t *nal; int n;
    if (i == 0) gpu_convert(&g, &b, W, H, nv);
    x264_encoder_encode(enc, &nal, &n, &in, &out);
  }
  e = (now_us() - e) / 30;
  gpu_convert(&g, &b, W, H, nv);
  struct { int x, y, Y, U, V; } want[] = {{100, 100, 63, 102, 240}, {W - 100, 100, 173, 42, 26}, {100, H - 100, 32, 240, 118}, {W - 100, H - 100, 235, 128, 128}};
  for (int i = 0; i < 4; i++) {
    int x = want[i].x, y = want[i].y, Y = nv[y * W + x], U = nv[W * H + y / 2 * W + (x & ~1)], V = nv[W * H + y / 2 * W + (x | 1)];
    if (abs(Y - want[i].Y) > 2 || abs(U - want[i].U) > 2 || abs(V - want[i].V) > 2) die("%s: wrong color at %d,%d: %d %d %d", node, x, y, Y, U, V);
  }
  printf("%s: %s, modifier %llx, 2560x1440: read %.1f ms, compress %.1f ms\n", node, g.name, (unsigned long long)b.modifier, t / 1000.0, e / 1000.0);
  return 0;
}

int main(int argc, char **argv) {
  if (argc == 4 && !strcmp(argv[1], "grab")) return grab(atoi(argv[2]), atoi(argv[3]));
  if (argc == 3 && !strcmp(argv[1], "decode")) return decode(strtoull(argv[2], NULL, 10));
  if (argc == 3 && !strcmp(argv[1], "test")) return test(argv[2]);
  fprintf(stderr, "started by Hearthguard\n");
  return 2;
}
