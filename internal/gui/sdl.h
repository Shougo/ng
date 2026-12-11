#ifndef NG_SDL_H
#define NG_SDL_H

#include <SDL3/SDL.h>

// Flattened view of the SDL_Event union fields ng uses.
typedef struct {
	Uint32 type;
	Uint64 age_ns; // how long the event waited in SDL's queue
	SDL_Keycode key;
	SDL_Keycode typed; // the character the key types with Shift/CapsLock/AltGr applied
	SDL_Keymod mod;
	int repeat;
	Uint32 keyboard;   // SDL_KeyboardID of a key event
	int scancode;      // of a key event
	Uint64 timestamp;  // the event's SDL timestamp, in ns
	int edit_start;  // SDL_EVENT_TEXT_EDITING: cursor, in characters
	int edit_length; // SDL_EVENT_TEXT_EDITING: selected characters
	float x, y; // pointer position, in window coordinates
	float wheel_x, wheel_y; // SDL_EVENT_MOUSE_WHEEL: steps, flipping undone
	int button;
	Uint32 state;
} ng_event;

void ng_flatten(const SDL_Event *e, ng_event *o);
char *ng_drop_data(const SDL_Event *e);
char *ng_event_text(const SDL_Event *e);
bool ng_set_text_input_area(SDL_Window *w, int x, int y, int width, int height, int cursor);
bool ng_init(void);
void ng_wake(void);
Uint32 ng_get_wake_type(void);
int ng_wait(SDL_Event *e);
int ng_poll(SDL_Event *e);
int ng_wait_timeout(SDL_Event *e, int ms);
char *ng_clipboard_text(void);
bool ng_preload_gl(void);
SDL_Window *ng_create_window(const char *title, int w, int h);
SDL_GLContext ng_gl_context(SDL_Window *w);
void *ng_gl_getproc(void);
float ng_pixel_density(SDL_Window *w);
bool ng_set_icon(SDL_Window *w, int width, int height, void *rgba);
bool ng_key_up_queued(int scancode);

#endif
