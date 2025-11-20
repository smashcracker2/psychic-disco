from django.contrib import admin

from .models import File, ReceivedFile


@admin.register(File)
class FileAdmin(admin.ModelAdmin):
    list_display = ("original_name", "owner", "size", "uploaded_at")
    search_fields = ("original_name", "owner__username")


@admin.register(ReceivedFile)
class ReceivedFileAdmin(admin.ModelAdmin):
    list_display = ("original_name", "owner", "from_username", "received_at", "transfer_id")
    search_fields = ("original_name", "owner__username", "from_username", "transfer_id")
